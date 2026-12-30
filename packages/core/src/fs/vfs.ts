import { exports } from "cloudflare:workers";
import { constants } from "node:fs";
import {
  basename,
  dirname,
  relative,
  resolve as resolvePath,
} from "node:path/posix";
import { setTimeout as delay } from "node:timers/promises";
import { ExponentialBackoff, handleType, retry } from "cockatiel";
import type { Permission } from "unix-permissions";
import {
  ConflictError,
  createSuperBlock,
  InvalidConfigError,
  type Dentry,
  type InodeIndex,
  type MountConfig,
  type SuperBlock,
} from "../drivers";
import type {
  Cred,
  MountRecord,
  VirtualFileSystem as IVirtualFileSystem,
} from "./interface";
import {
  EACCES,
  EBUSY,
  EEXIST,
  EINVAL,
  EIO,
  EISDIR,
  ENOENT,
  ENOTDIR,
  ENOTEMPTY,
  EXDEV,
  rethrow,
} from "./errors";
import * as vPath from "../vPath";
import { LOCK_TTL_MS } from "./lock";
import { canAccess } from "./util";

type CachedMount = MountRecord & { sb?: SuperBlock };

const ROOT_INDEX = 0;

const CASSpin = <Result>(fn: () => Promise<Result>) =>
  retry(handleType(ConflictError), {
    backoff: new ExponentialBackoff(),
  }).execute(fn);

export class VirtualFileSystem implements IVirtualFileSystem {
  private lockManager;
  private mountManager;
  private mounts?: Promise<CachedMount[]>;
  private heldLocks = new Map<
    string,
    { sbId: string; index: InodeIndex; renewal: ReturnType<typeof setInterval> }
  >();

  constructor(private readonly cred: Cred) {
    this.lockManager = exports.LockManager.getByName("global");
    this.mountManager = exports.MountManager.getByName("global");
  }

  private async loadMounts() {
    try {
      return await (this.mounts ??= this.mountManager.list());
    } catch (err) {
      this.mounts = undefined;
      rethrow(err);
    }
  }

  private async matchMount(path: Dentry, records?: CachedMount[]) {
    const normalized = resolvePath("/", path);
    const mount = (records ?? (await this.loadMounts())).reduce<
      CachedMount | undefined
    >(
      (best, record) =>
        vPath.isWithin(normalized, record.path) &&
        (!best || record.path.length > best.path.length)
          ? record
          : best,
      undefined,
    );
    if (!mount) throw new ENOENT(path);
    // Longest-prefix routing skips ancestors in the parent filesystem.
    if (mount.path !== "/") {
      const parent = await this.matchMount(dirname(mount.path), records);
      const { inode } = (await this.resolve(parent.sb, parent.path)).at(-1)!;
      if (!canAccess(this.cred, inode, "execute")) throw new EACCES(mount.path);
    }
    return {
      sb: (mount.sb ??= createSuperBlock(mount.config)),
      mountPath: mount.path,
      path: `/${relative(mount.path, normalized)}`,
    };
  }

  private async resolve(sb: SuperBlock, path: Dentry) {
    const snapshots = [await sb.getInode(ROOT_INDEX)];
    for (const name of path.split("/").filter(Boolean)) {
      const { inode } = snapshots.at(-1)!;
      if (inode.kind !== "dir") throw new ENOTDIR(name);
      if (!canAccess(this.cred, inode, "execute")) throw new EACCES(path);
      const index = inode.namespaceOperations.lookup(name);
      if (index === null) throw new ENOENT(path);
      snapshots.push(await sb.getInode(index));
    }
    return snapshots;
  }

  private async resolveParent(sb: SuperBlock, path: Dentry) {
    if (path === "/") throw new ENOENT(path);
    const snapshots = await this.resolve(sb, dirname(path));
    const { inode: parent } = snapshots.at(-1)!;
    if (parent.kind !== "dir") throw new ENOTDIR(path);
    if (!canAccess(this.cred, parent, "execute")) throw new EACCES(path);
    return {
      parent,
      name: basename(path),
      pathVersions: snapshots.map(
        ({ inode, version }) => [inode.index, version] as const,
      ),
    };
  }

  private async lock(sbId: string, index: InodeIndex) {
    const lockToken = crypto.randomUUID();
    try {
      for (
        let wait = 100;
        !(await this.lockManager.tryLock(sbId, index, lockToken));
        wait = Math.min(wait * 2, 1000)
      ) {
        await delay(wait);
      }
    } catch (err) {
      rethrow(err);
    }
    const renewal = setInterval(() => {
      void this.lockManager
        .renew(sbId, index, lockToken)
        .catch((err) =>
          console.warn("Failed to renew write lock", sbId, index, err),
        );
    }, LOCK_TTL_MS / 2);
    this.heldLocks.set(lockToken, { sbId, index, renewal });
    return lockToken;
  }

  private async unlock(lockToken: string) {
    const held = this.heldLocks.get(lockToken);
    if (!held) throw new EIO(`lock ${lockToken} is not held`);
    clearInterval(held.renewal);
    this.heldLocks.delete(lockToken);
    try {
      await this.lockManager.unlock(held.sbId, held.index, lockToken);
    } catch (err) {
      rethrow(err);
    }
  }

  async mount(path: Dentry, config: MountConfig) {
    if (this.cred.uid !== 0) throw new EACCES(path);
    const normalized = resolvePath("/", path);
    try {
      createSuperBlock(config);
    } catch (err) {
      if (err instanceof InvalidConfigError) throw new EINVAL(err.message);
      throw err;
    }

    const parentCheck = await (async () => {
      if (normalized === "/") return;
      const mounts = await this.loadMounts();
      if (mounts.some((m) => m.path === normalized)) throw new EBUSY(path);
      const { sb, path: relativePath } = await this.matchMount(
        normalized,
        mounts,
      );
      const snapshots = await this.resolve(sb, relativePath);
      if (snapshots.at(-1)!.inode.kind !== "dir") throw new ENOTDIR(path);
      return {
        sb,
        relativePath,
        pathVersions: snapshots.map(
          ({ inode, version }) => [inode.index, version] as const,
        ),
      };
    })();

    try {
      await this.mountManager.mount(normalized, config);
    } catch (err) {
      rethrow(err);
    }
    this.mounts = undefined;
    if (!parentCheck) return;
    try {
      await parentCheck.sb
        .compareExchangeInode({
          compare: parentCheck.pathVersions,
          exchange: [],
        })
        .catch(async (err: unknown) => {
          if (!(err instanceof ConflictError)) throw err;
          if (
            (await this.resolve(parentCheck.sb, parentCheck.relativePath)).at(
              -1,
            )!.inode.kind !== "dir"
          )
            throw new ENOTDIR(path);
        });
    } catch (err) {
      await this.mountManager.umount(normalized).catch(() => {});
      throw err;
    }
  }

  async umount2(path: Dentry, flags: 2) {
    if (this.cred.uid !== 0) throw new EACCES(path);
    if (flags !== 2)
      throw new EINVAL(`unsupported umount2 flags ${String(flags)}`);
    try {
      await this.mountManager.umount(resolvePath("/", path));
    } catch (err) {
      rethrow(err);
    }
    this.mounts = undefined;
  }

  async listMounts() {
    if (this.cred.uid !== 0) throw new EACCES("Permission denied");
    return (await this.loadMounts()).map(({ path, config }) => ({
      path,
      config,
    }));
  }

  userOperations = {
    pwrite: async (
      path: Dentry,
      data: ReadableStream<Uint8Array>,
      size: number,
      {
        offset = 0,
        flags = 0,
        mode,
      }: { offset?: number; flags?: number; mode?: Permission } = {},
    ) => {
      if (flags & ~(constants.O_CREAT | constants.O_TRUNC | constants.O_DIRECT))
        throw new EINVAL(`unsupported pwrite flags ${flags}`);
      const create = Boolean(flags & constants.O_CREAT);
      if (create && !mode) throw new EINVAL("O_CREAT requires mode");
      const truncate = Boolean(flags & constants.O_TRUNC);
      const direct = Boolean(flags & constants.O_DIRECT) && !truncate;
      const { sb, path: relativePath } = await this.matchMount(path);
      if (relativePath === "/") throw new EISDIR(path);
      const { inode, lockToken } = await CASSpin(async () => {
        const entry = await this.resolveParent(sb, relativePath);
        const existing = entry.parent.namespaceOperations.lookup(entry.name);
        if (existing === null) {
          if (!create) throw new ENOENT(path);
          if (!canAccess(this.cred, entry.parent, "write"))
            throw new EACCES(path);
        }
        const index =
          existing ??
          (
            await sb.createInode({
              kind: "file",
              permission: mode!,
              uid: this.cred.uid,
              gid: entry.parent.gid,
            })
          ).inode.index;
        const lockToken = direct ? undefined : await this.lock(sb.id, index);
        try {
          const { inode } = await sb.getInode(index);
          if (inode.kind !== "file") throw new EISDIR(path);
          if (existing !== null && !canAccess(this.cred, inode, "write"))
            throw new EACCES(path);
          if (existing === null) {
            const compare = entry.pathVersions.slice(
              entry.parent.namespaceOperations.list().size === 0 ? -2 : -1,
            );
            entry.parent.namespaceOperations.create(entry.name, index);
            entry.parent.modifiedTime = Date.now();
            await sb.compareExchangeInode({
              compare,
              exchange: [entry.parent],
            });
          }
          return { inode, lockToken };
        } catch (err) {
          if (lockToken) await this.unlock(lockToken);
          throw err;
        }
      });

      try {
        const written = await inode.fileOperations.splice(
          data,
          size,
          offset,
          flags,
        );
        await CASSpin(async () => {
          const fresh = await sb.getInode(inode.index);
          await sb.compareExchangeInode({
            compare: [[inode.index, fresh.version]],
            exchange: [
              Object.assign(fresh.inode, {
                size: truncate
                  ? written
                  : Math.max(fresh.inode.size, offset + written),
                modifiedTime: Date.now(),
              }),
            ],
          });
        });
      } finally {
        if (lockToken) await this.unlock(lockToken);
      }
    },

    pread: async (path: Dentry, offset?: number, length?: number) => {
      const { sb, path: relativePath } = await this.matchMount(path);
      const { inode } = (await this.resolve(sb, relativePath)).at(-1)!;
      if (inode.kind !== "file") throw new EISDIR(path);
      if (!canAccess(this.cred, inode, "read")) throw new EACCES(path);
      return inode.fileOperations.read(offset, length);
    },

    mkdir: async (path: Dentry, mode: Permission) => {
      const normalized = resolvePath("/", path);
      const mounts = await this.loadMounts();
      if (mounts.some((m) => m.path === normalized)) throw new EEXIST(path);
      const { sb, path: relativePath } = await this.matchMount(
        normalized,
        mounts,
      );
      await CASSpin(async () => {
        const entry = await this.resolveParent(sb, relativePath);
        if (!canAccess(this.cred, entry.parent, "write"))
          throw new EACCES(path);
        if (entry.parent.namespaceOperations.lookup(entry.name) !== null)
          throw new EEXIST(path);
        const { inode } = await sb.createInode({
          kind: "dir",
          permission: mode,
          uid: this.cred.uid,
          gid: entry.parent.gid,
        });
        const compare = entry.pathVersions.slice(
          entry.parent.namespaceOperations.list().size === 0 ? -2 : -1,
        );
        entry.parent.namespaceOperations.create(entry.name, inode.index);
        entry.parent.modifiedTime = Date.now();
        await sb.compareExchangeInode({ compare, exchange: [entry.parent] });
      });
    },

    remove: async (path: Dentry) => {
      const normalized = resolvePath("/", path);
      const mounts = await this.loadMounts();
      if (mounts.some((m) => m.path === normalized)) throw new EBUSY(path);
      if (mounts.some((m) => vPath.isWithin(m.path, normalized)))
        throw new ENOTEMPTY(path);
      const { sb, path: relativePath } = await this.matchMount(
        normalized,
        mounts,
      );
      await CASSpin(async () => {
        const entry = await this.resolveParent(sb, relativePath);
        if (!canAccess(this.cred, entry.parent, "write"))
          throw new EACCES(path);
        const index = entry.parent.namespaceOperations.lookup(entry.name);
        if (index === null) throw new ENOENT(path);
        const { inode, version } = await sb.getInode(index);
        const compare = entry.pathVersions.slice(-1);
        if (inode.kind === "dir") {
          if (inode.namespaceOperations.list().size > 0)
            throw new ENOTEMPTY(path);
          compare.push([index, version]);
        }
        entry.parent.namespaceOperations.delete(entry.name);
        entry.parent.modifiedTime = Date.now();
        await sb.compareExchangeInode({ compare, exchange: [entry.parent] });
      });
    },

    rename: async (from: Dentry, to: Dentry) => {
      const normalizedFrom = resolvePath("/", from);
      const normalizedTo = resolvePath("/", to);
      const mounts = await this.loadMounts();
      if (mounts.some((m) => vPath.isWithin(m.path, normalizedFrom)))
        throw new EBUSY(from);
      if (mounts.some((m) => vPath.isWithin(m.path, normalizedTo)))
        throw new EBUSY(to);
      const source = await this.matchMount(normalizedFrom, mounts);
      const target = await this.matchMount(normalizedTo, mounts);
      if (
        source.mountPath !== target.mountPath ||
        source.sb.id !== target.sb.id
      )
        throw new EXDEV(`${from} -> ${to}`);
      const { sb } = source;
      await CASSpin(async () => {
        const src = await this.resolveParent(sb, source.path);
        if (!canAccess(this.cred, src.parent, "write")) throw new EACCES(from);
        const index = src.parent.namespaceOperations.lookup(src.name);
        if (index === null) throw new ENOENT(from);

        const dst =
          source.path === target.path
            ? src
            : await this.resolveParent(sb, target.path);
        if (!canAccess(this.cred, dst.parent, "write")) throw new EACCES(to);
        const sameDir = src.parent.index === dst.parent.index;
        const parent = sameDir ? src.parent : dst.parent;
        const existing = parent.namespaceOperations.lookup(dst.name);
        if (existing === index) return;

        const kind =
          !sameDir || existing !== null
            ? (await sb.getInode(index)).inode.kind
            : undefined;
        const dstChecks = sameDir
          ? []
          : dst.pathVersions.slice(
              kind === "dir"
                ? 0
                : parent.namespaceOperations.list().size === 0
                  ? -2
                  : -1,
            );
        if (kind === "dir" && dstChecks.some(([id]) => id === index))
          throw new EISDIR("cannot move directory into itself");
        const compare = [...src.pathVersions.slice(-1), ...dstChecks];

        if (existing !== null) {
          const { inode, version } = await sb.getInode(existing);
          if (inode.kind !== kind)
            throw inode.kind === "dir" ? new EISDIR(to) : new ENOTDIR(to);
          if (inode.kind === "dir") {
            if (inode.namespaceOperations.list().size > 0)
              throw new ENOTEMPTY(to);
            compare.push([inode.index, version]);
          }
          parent.namespaceOperations.delete(dst.name);
        }

        src.parent.namespaceOperations.delete(src.name);
        parent.namespaceOperations.create(dst.name, index);
        src.parent.modifiedTime = parent.modifiedTime = Date.now();
        await sb.compareExchangeInode({
          compare,
          exchange: sameDir ? [parent] : [src.parent, parent],
        });
      });
    },

    readdir: async (path: Dentry) => {
      const normalized = resolvePath("/", path);
      const mounts = await this.loadMounts();
      const { sb, path: relativePath } = await this.matchMount(
        normalized,
        mounts,
      );
      const { inode } = (await this.resolve(sb, relativePath)).at(-1)!;
      if (inode.kind !== "dir") throw new ENOTDIR(path);
      if (!canAccess(this.cred, inode, "read")) throw new EACCES(path);
      return [
        ...new Set([
          ...inode.namespaceOperations.list().keys(),
          ...mounts
            .filter((m) => m.path !== "/" && dirname(m.path) === normalized)
            .map((m) => basename(m.path)),
        ]),
      ];
    },

    stat: async (path: Dentry) => {
      const { sb, path: relativePath } = await this.matchMount(path);
      const { inode } = (await this.resolve(sb, relativePath)).at(-1)!;
      return {
        kind: inode.kind,
        uid: inode.uid,
        gid: inode.gid,
        size: inode.size,
        permission: inode.permission,
        modifiedTime: inode.modifiedTime,
      };
    },

    chmod: async (path: Dentry, mode: Permission) => {
      const { sb, path: relativePath } = await this.matchMount(path);
      await CASSpin(async () => {
        const { inode, version } = (await this.resolve(sb, relativePath)).at(
          -1,
        )!;
        if (this.cred.uid !== 0 && this.cred.uid !== inode.uid)
          throw new EACCES(path);
        inode.permission = mode;
        inode.modifiedTime = Date.now();
        await sb.compareExchangeInode({
          compare: [[inode.index, version]],
          exchange: [inode],
        });
      });
    },

    chown: async (path: Dentry, uid: number, gid: number) => {
      const { sb, path: relativePath } = await this.matchMount(path);
      await CASSpin(async () => {
        const { inode, version } = (await this.resolve(sb, relativePath)).at(
          -1,
        )!;
        if (
          this.cred.uid !== 0 &&
          (uid !== -1 ||
            this.cred.uid !== inode.uid ||
            (gid !== -1 &&
              gid !== this.cred.gid &&
              !this.cred.groups?.includes(gid)))
        )
          throw new EACCES(path);
        if (uid !== -1) inode.uid = uid;
        if (gid !== -1) inode.gid = gid;
        await sb.compareExchangeInode({
          compare: [[inode.index, version]],
          exchange: [inode],
        });
      });
    },

    getXAttr: async (path: Dentry, key: string) => {
      const { sb, path: relativePath } = await this.matchMount(path);
      const { inode } = (await this.resolve(sb, relativePath)).at(-1)!;
      if (!canAccess(this.cred, inode, "read")) throw new EACCES(path);
      return inode.inodeOperations.getXAttr(key);
    },

    setXAttr: async (path: Dentry, key: string, value: string) => {
      const { sb, path: relativePath } = await this.matchMount(path);
      await CASSpin(async () => {
        const { inode, version } = (await this.resolve(sb, relativePath)).at(
          -1,
        )!;
        if (!canAccess(this.cred, inode, "write")) throw new EACCES(path);
        inode.inodeOperations.setXAttr(key, value);
        await sb.compareExchangeInode({
          compare: [[inode.index, version]],
          exchange: [inode],
        });
      });
    },

    deleteXAttr: async (path: Dentry, key: string) => {
      const { sb, path: relativePath } = await this.matchMount(path);
      await CASSpin(async () => {
        const { inode, version } = (await this.resolve(sb, relativePath)).at(
          -1,
        )!;
        if (!canAccess(this.cred, inode, "write")) throw new EACCES(path);
        if (!inode.inodeOperations.deleteXAttr(key)) return;
        await sb.compareExchangeInode({
          compare: [[inode.index, version]],
          exchange: [inode],
        });
      });
    },

    listXAttrs: async (path: Dentry) => {
      const { sb, path: relativePath } = await this.matchMount(path);
      const { inode } = (await this.resolve(sb, relativePath)).at(-1)!;
      if (!canAccess(this.cred, inode, "read")) throw new EACCES(path);
      return Object.fromEntries(inode.inodeOperations.listXAttr());
    },

    flock: async (path: Dentry) => {
      const { sb, path: relativePath } = await this.matchMount(path);
      const { inode } = (await this.resolve(sb, relativePath)).at(-1)!;
      if (!canAccess(this.cred, inode, "write")) throw new EACCES(path);
      return this.lock(sb.id, inode.index);
    },

    funlock: (lockToken: string) => this.unlock(lockToken),
  };
}
