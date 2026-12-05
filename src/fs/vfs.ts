import { DurableObject } from "cloudflare:workers";
import { constants } from "node:fs";
import { setTimeout as delay } from "node:timers/promises";
import { Permission } from "unix-permissions";
import type {
  InodeIndex,
  Stat,
  SuperBlock,
  VirtualFileSystem as IVirtualFileSystem,
} from "./interface";
import {
  AlreadyExistsError,
  ConflictError,
  DirectoryNotEmptyError,
  InternalError,
  IsDirectoryError,
  NotDirectoryError,
  NotFoundError,
  rethrow,
} from "./errors";

type Dentry = string;

const ROOT_INDEX = 0;

const CASSpin = async <Result>(fn: () => Promise<Result>): Promise<Result> => {
  while (true) {
    try {
      return await fn();
    } catch (err) {
      if (!(err instanceof ConflictError)) throw err;
    }
  }
};

function parsePath(path: Dentry): string[] {
  return path.split("/").filter(Boolean);
}

export class VirtualFileSystem implements IVirtualFileSystem {
  private mounts = new Map<string, SuperBlock>();
  private locks: DurableObjectStub<LockServiceState>;
  private heldLocks = new Map<
    string,
    { index: InodeIndex; renewal: ReturnType<typeof setInterval> }
  >();

  constructor(lockService: DurableObjectNamespace<LockServiceState>) {
    this.locks = lockService.get(lockService.idFromName("global"));
  }

  register_filesystem(b: SuperBlock, path: Dentry): void {
    this.mounts.set(path, b);
  }

  unregister_filesystem(b: SuperBlock): void {
    for (const [path, sb] of this.mounts) {
      if (sb === b) this.mounts.delete(path);
    }
  }

  private superBlock(): SuperBlock {
    const sb = this.mounts.values().next().value;
    if (!sb) throw new InternalError("no filesystem mounted");
    return sb;
  }

  private async resolve(path: Dentry) {
    const sb = this.superBlock();
    const snapshots = [await sb.getInode(ROOT_INDEX)];
    for (const name of parsePath(path)) {
      const { inode } = snapshots.at(-1)!;
      if (inode.kind !== "dir") throw new NotDirectoryError(name);
      const index = inode.namespaceOperations.lookup(name);
      if (index === null) throw new NotFoundError(path);
      snapshots.push(await sb.getInode(index));
    }
    return snapshots;
  }

  private async resolveParent(path: Dentry) {
    const parts = parsePath(path);
    const name = parts.pop();
    if (name === undefined) throw new NotFoundError(path);
    const snapshots = await this.resolve(`/${parts.join("/")}`);
    const { inode: parent } = snapshots.at(-1)!;
    if (parent.kind !== "dir") throw new NotDirectoryError(path);
    return {
      parent,
      name,
      pathVersions: snapshots.map(
        ({ inode, version }) => [inode.index, version] as const,
      ),
    };
  }

  private async lock(index: InodeIndex): Promise<string> {
    const lockToken = crypto.randomUUID();
    try {
      for (
        let wait = 100;
        !(await this.locks.tryLock(index, lockToken));
        wait = Math.min(wait * 2, 1000)
      ) {
        await delay(wait);
      }
    } catch (err) {
      rethrow(err);
    }
    const renewal = setInterval(() => {
      void this.locks.renew(index, lockToken).catch((err) => {
        console.warn("Failed to renew write lock", index, err);
      });
    }, LOCK_TTL_MS / 2);
    this.heldLocks.set(lockToken, { index, renewal });
    return lockToken;
  }

  private async unlock(lockToken: string): Promise<void> {
    const lock = this.heldLocks.get(lockToken);
    if (!lock) throw new InternalError(`lock ${lockToken} is not held`);
    clearInterval(lock.renewal);
    this.heldLocks.delete(lockToken);
    try {
      await this.locks.unlock(lock.index, lockToken);
    } catch (err) {
      rethrow(err);
    }
  }

  userOperations = {
    splice: async (
      path: Dentry,
      data: ReadableStream<Uint8Array>,
      size: number,
      offset = 0,
      flags = 0,
    ): Promise<void> => {
      const truncate = Boolean(flags & constants.O_TRUNC);
      const direct = Boolean(flags & constants.O_DIRECT) && !truncate;
      const sb = this.superBlock();
      const { inode, lockToken } = await CASSpin(async () => {
        const entry = await this.resolveParent(path);
        const existing = entry.parent.namespaceOperations.lookup(entry.name);
        const index =
          existing ?? (await sb.createInode("file", "rw-r--r--")).inode.index;
        const lockToken = direct ? undefined : await this.lock(index);
        try {
          const { inode } = await sb.getInode(index);
          if (inode.kind !== "file") throw new IsDirectoryError(path);

          if (existing === null) {
            const compare = entry.pathVersions.slice(
              entry.parent.namespace.size === 0 ? -2 : -1,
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

    read: async (path: Dentry, offset?: number, length?: number) => {
      const { inode } = (await this.resolve(path)).at(-1)!;
      if (inode.kind !== "file") throw new IsDirectoryError(path);
      return inode.fileOperations.read(offset, length);
    },

    mkdir: async (path: Dentry): Promise<void> => {
      const sb = this.superBlock();
      await CASSpin(async () => {
        const entry = await this.resolveParent(path);
        if (entry.parent.namespaceOperations.lookup(entry.name) !== null) {
          throw new AlreadyExistsError(path);
        }
        const { inode } = await sb.createInode("dir", "rwxr-xr-x");
        const compare = entry.pathVersions.slice(
          entry.parent.namespace.size === 0 ? -2 : -1,
        );
        entry.parent.namespaceOperations.create(entry.name, inode.index);
        entry.parent.modifiedTime = Date.now();
        await sb.compareExchangeInode({ compare, exchange: [entry.parent] });
      });
    },

    remove: async (path: Dentry): Promise<void> => {
      const sb = this.superBlock();
      await CASSpin(async () => {
        const entry = await this.resolveParent(path);
        const index = entry.parent.namespaceOperations.lookup(entry.name);
        if (index === null) throw new NotFoundError(path);
        const { inode, version } = await sb.getInode(index);
        const compare = entry.pathVersions.slice(-1);
        if (inode.kind === "dir") {
          if (inode.namespace.size > 0) throw new DirectoryNotEmptyError(path);
          compare.push([index, version]);
        }
        entry.parent.namespaceOperations.delete(entry.name);
        entry.parent.modifiedTime = Date.now();
        await sb.compareExchangeInode({ compare, exchange: [entry.parent] });
      });
    },

    rename: async (from: Dentry, to: Dentry): Promise<void> => {
      const sb = this.superBlock();
      await CASSpin(async () => {
        const src = await this.resolveParent(from);
        const index = src.parent.namespaceOperations.lookup(src.name);
        if (index === null) throw new NotFoundError(from);

        const dst = from === to ? src : await this.resolveParent(to);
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
              kind === "dir" ? 0 : parent.namespace.size === 0 ? -2 : -1,
            );
        if (kind === "dir" && dstChecks.some(([id]) => id === index)) {
          throw new IsDirectoryError("cannot move directory into itself");
        }
        const compare = [...src.pathVersions.slice(-1), ...dstChecks];

        if (existing !== null) {
          const { inode, version } = await sb.getInode(existing);
          if (inode.kind !== kind) {
            throw inode.kind === "dir"
              ? new IsDirectoryError(to)
              : new NotDirectoryError(to);
          }
          if (inode.kind === "dir") {
            if (inode.namespace.size > 0) throw new DirectoryNotEmptyError(to);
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

    list: async (path: Dentry): Promise<Dentry[]> => {
      const { inode } = (await this.resolve(path)).at(-1)!;
      if (inode.kind !== "dir") throw new NotDirectoryError(path);
      return [...inode.namespace.keys()];
    },

    stat: async (path: Dentry): Promise<Stat> => {
      const { inode } = (await this.resolve(path)).at(-1)!;
      return {
        kind: inode.kind,
        size: inode.size,
        permission: inode.permission,
        modifiedTime: inode.modifiedTime,
      };
    },

    chmod: async (path: Dentry, mode: Permission): Promise<void> => {
      const sb = this.superBlock();
      await CASSpin(async () => {
        const { inode, version } = (await this.resolve(path)).at(-1)!;
        inode.permission = mode;
        inode.modifiedTime = Date.now();
        await sb.compareExchangeInode({
          compare: [[inode.index, version]],
          exchange: [inode],
        });
      });
    },

    getXAttr: async (path: Dentry, key: string): Promise<string | null> => {
      const { inode } = (await this.resolve(path)).at(-1)!;
      return inode.inodeOperations.getXAttr(key);
    },

    setXAttr: async (
      path: Dentry,
      key: string,
      value: string,
    ): Promise<void> => {
      const sb = this.superBlock();
      await CASSpin(async () => {
        const { inode, version } = (await this.resolve(path)).at(-1)!;
        inode.inodeOperations.setXAttr(key, value);
        await sb.compareExchangeInode({
          compare: [[inode.index, version]],
          exchange: [inode],
        });
      });
    },

    listXAttrs: async (path: Dentry): Promise<Record<string, string>> => {
      const { inode } = (await this.resolve(path)).at(-1)!;
      return Object.fromEntries(inode.inodeOperations.listXAttr());
    },

    flock: async (path: Dentry) => {
      const { index } = (await this.resolve(path)).at(-1)!.inode;
      return this.lock(index);
    },

    funlock: (lockToken: string) => this.unlock(lockToken),
  };
}

const LOCK_TTL_MS = 20_000;

export class LockServiceState extends DurableObject {
  constructor(ctx: DurableObjectState, env: CloudflareBindings) {
    super(ctx, env);
    void this.ctx.blockConcurrencyWhile(async () => {
      this.ctx.storage.sql.exec(`
        CREATE TABLE IF NOT EXISTS inode_locks (
          idx INTEGER PRIMARY KEY,
          lockToken TEXT NOT NULL,
          expires INTEGER NOT NULL
        )
      `);
      if ((await this.ctx.storage.getAlarm()) === null)
        await this.ctx.storage.setAlarm(Date.now() + 24 * 60 * 60 * 1000);
    });
  }

  async alarm(): Promise<void> {
    await this.ctx.storage.setAlarm(Date.now() + 24 * 60 * 60 * 1000);
    this.ctx.storage.sql.exec(
      "DELETE FROM inode_locks WHERE expires <= ?",
      Date.now(),
    );
  }

  tryLock(index: number, lockToken: string): boolean {
    const now = Date.now();
    const { rowsWritten } = this.ctx.storage.sql.exec(
      `INSERT INTO inode_locks (idx, lockToken, expires) VALUES (?, ?, ?)
       ON CONFLICT(idx) DO UPDATE SET lockToken = excluded.lockToken, expires = excluded.expires
       WHERE inode_locks.expires <= ? OR inode_locks.lockToken = excluded.lockToken`,
      index,
      lockToken,
      now + LOCK_TTL_MS,
      now,
    );
    return rowsWritten === 1;
  }

  renew(index: number, lockToken: string): void {
    const { rowsWritten } = this.ctx.storage.sql.exec(
      "UPDATE inode_locks SET expires = ? WHERE idx = ? AND lockToken = ?",
      Date.now() + LOCK_TTL_MS,
      index,
      lockToken,
    );
    if (rowsWritten !== 1)
      throw new InternalError(`inode ${index} is not locked by ${lockToken}`);
  }

  unlock(index: number, lockToken: string): void {
    const { rowsWritten } = this.ctx.storage.sql.exec(
      "DELETE FROM inode_locks WHERE idx = ? AND lockToken = ?",
      index,
      lockToken,
    );
    if (rowsWritten !== 1)
      throw new InternalError(`inode ${index} is not locked by ${lockToken}`);
  }
}
