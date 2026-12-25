import { DurableObject, env } from "cloudflare:workers";
import { constants } from "node:fs";
import { setTimeout as delay } from "node:timers/promises";
import { Permission } from "unix-permissions";
import type { Inode, SuperBlock } from "./interface";
import { rethrow, ConflictError, InternalError } from "./errors";
import { createObjectStore, type ObjectStoreConfig } from "./object-store";

const ROOT_INDEX = 0;
const RECONCILE_INTERVAL_MS = 3 * 60 * 60 * 1000;

type InodeRow = {
  idx: number;
  uid: number;
  gid: number;
  kind: "file" | "dir";
  size: number;
  permission: Permission;
  accessTime: number;
  modifiedTime: number;
  xattrs: string;
  namespace: string | null;
  version: number;
};

type MultipartUpload = {
  uploadId: string;
  partSize: number;
  parts: { partNumber: number; etag: string; size: number }[];
};

export class DurableObjectSuperBlock implements SuperBlock {
  private static configuredStores = new Map<string, string>();
  readonly id;
  private readonly state;
  private readonly store;
  private directories?: Promise<Map<number, InodeRow>>;

  constructor(private readonly storeConfig: ObjectStoreConfig) {
    this.store = createObjectStore(storeConfig);
    this.id = this.store.id;
    this.state = env.DurableObjectSuperBlockState.get(
      env.DurableObjectSuperBlockState.idFromName(this.id),
    );
  }

  async createInode<K extends Inode["kind"]>(init: {
    kind: K;
    permission: Permission;
    uid: number;
    gid: number;
  }): Promise<{
    inode: Extract<Inode, { kind: K }>;
    readonly version: number;
  }> {
    try {
      const record = await this.state.allocate(init);
      return {
        inode: this.materialize(record) as Extract<Inode, { kind: K }>,
        version: record.version,
      };
    } catch (err) {
      rethrow(err);
    }
  }

  async getInode(i: number) {
    try {
      const directories = await (this.directories ??= this.state
        .get("dir")
        .then((rows) => new Map(rows.map((row) => [row.idx, row]))));
      const record = directories.get(i) ?? (await this.state.get(i)).at(0);
      if (!record) throw new InternalError(`inode ${i} not found`);
      return { inode: this.materialize(record), version: record.version };
    } catch (err) {
      rethrow(err);
    }
  }

  async compareExchangeInode({
    compare = [],
    exchange,
  }: {
    compare?: readonly (readonly [index: number, version: number])[];
    exchange: readonly Inode[];
  }) {
    try {
      await this.state.compareExchange(
        compare,
        exchange.map((inode) => ({
          idx: inode.index,
          uid: inode.uid,
          gid: inode.gid,
          kind: inode.kind,
          size: inode.size,
          permission: inode.permission,
          accessTime: inode.accessTime,
          modifiedTime: inode.modifiedTime,
          xattrs: JSON.stringify(
            Object.fromEntries(inode.inodeOperations.listXAttr()),
          ),
          namespace:
            inode.kind === "dir"
              ? JSON.stringify(
                  Object.fromEntries(inode.namespaceOperations.list()),
                )
              : null,
        })),
      );
      if (exchange.some((inode) => inode.kind === "dir"))
        this.directories = undefined;
    } catch (err) {
      this.directories = undefined;
      rethrow(err);
    }
  }

  private materialize(record: InodeRow): Inode {
    const xattrs = new Map(
      Object.entries(JSON.parse(record.xattrs) as Record<string, string>),
    );
    const base = {
      index: record.idx,
      uid: record.uid,
      gid: record.gid,
      size: record.size,
      permission: record.permission,
      accessTime: record.accessTime,
      modifiedTime: record.modifiedTime,
      inodeOperations: {
        getXAttr: (key: string) => xattrs.get(key) ?? null,
        setXAttr: (key: string, value: string) => {
          const replaced = xattrs.has(key);
          xattrs.set(key, value);
          return replaced;
        },
        listXAttr: () => new Map(xattrs),
      },
    };

    if (record.kind === "file") {
      const key = `content/${record.idx}`;
      const ensureConfigured = async () => {
        const serialized = JSON.stringify(this.storeConfig);
        if (
          DurableObjectSuperBlock.configuredStores.get(this.id) !== serialized
        ) {
          await this.state.configure(this.storeConfig);
          DurableObjectSuperBlock.configuredStores.set(this.id, serialized);
        }
      };
      return {
        ...base,
        kind: "file",
        fileOperations: {
          read: async (offset, length) => {
            try {
              await ensureConfigured();
              await this.state.completeMultipart(record.idx);
              if (record.size === 0 || (length !== undefined && length <= 0))
                return new Response().body!;
              return (
                (await this.store.get(
                  key,
                  offset !== undefined
                    ? { offset, length }
                    : length !== undefined
                      ? { length }
                      : undefined,
                )) ?? new Response().body!
              );
            } catch (err) {
              rethrow(err);
            }
          },
          splice: async (data, size, offset = 0, flags = 0) => {
            try {
              await ensureConfigured();
              const reset =
                Boolean(flags & constants.O_TRUNC) ||
                (offset === 0 &&
                  (!this.store.multipart ||
                    size < this.store.multipart.minPartSize));
              const { token, upload } = await this.state.beginWrite(
                record.idx,
                {
                  size,
                  offset,
                  reset,
                },
              );
              let part;
              try {
                if (!upload) {
                  await this.store.put(key, data, size);
                } else {
                  if (!this.store.multipart)
                    throw new InternalError(
                      `multipart not supported for ${record.idx}`,
                    );
                  part = {
                    ...(await this.store.multipart.uploadPart(
                      key,
                      upload.uploadId,
                      offset / upload.partSize + 1,
                      data,
                      size,
                    )),
                    size,
                  };
                }
                return size;
              } finally {
                await this.state.endWrite(record.idx, token, part);
              }
            } catch (err) {
              rethrow(err);
            }
          },
        },
      };
    }

    const namespace = new Map(
      Object.entries(
        JSON.parse(record.namespace ?? "{}") as Record<string, number>,
      ),
    );
    return {
      ...base,
      kind: "dir",
      namespaceOperations: {
        lookup: (name) => namespace.get(name) ?? null,
        create: (dentry, inode) => {
          namespace.set(dentry, inode);
        },
        delete: (dentry) => {
          namespace.delete(dentry);
        },
        list: () => new Map(namespace),
      },
    };
  }
}

export class DurableObjectSuperBlockState extends DurableObject {
  private active = new Map<
    string,
    { index: number; promise: Promise<void>; done: () => void }
  >();

  constructor(ctx: DurableObjectState, env: CloudflareBindings) {
    super(ctx, env);
    void this.ctx.blockConcurrencyWhile(async () => {
      const { sql } = this.ctx.storage;
      sql.exec(`
        CREATE TABLE IF NOT EXISTS inodes (
          idx INTEGER PRIMARY KEY AUTOINCREMENT,
          uid INTEGER NOT NULL,
          gid INTEGER NOT NULL,
          kind TEXT NOT NULL,
          size INTEGER NOT NULL,
          permission TEXT NOT NULL,
          accessTime INTEGER NOT NULL,
          modifiedTime INTEGER NOT NULL,
          xattrs TEXT NOT NULL,
          namespace TEXT,
          version INTEGER NOT NULL
        )
      `);
      sql.exec(`
        CREATE INDEX IF NOT EXISTS directories ON inodes(idx) WHERE kind = 'dir'
      `);
      sql.exec(`
        CREATE TABLE IF NOT EXISTS multipart_uploads (
          inode INTEGER PRIMARY KEY,
          uploadId TEXT NOT NULL,
          parts TEXT NOT NULL
        )
      `);
      sql.exec(`
        CREATE TABLE IF NOT EXISTS meta (
          key TEXT PRIMARY KEY,
          value TEXT NOT NULL
        )
      `);
      if (
        sql.exec(`SELECT idx FROM inodes WHERE idx = ?`, ROOT_INDEX).toArray()
          .length === 0
      ) {
        const now = Date.now();
        sql.exec(
          `INSERT INTO inodes (idx, uid, gid, kind, size, permission, accessTime, modifiedTime, xattrs, namespace, version) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
          ROOT_INDEX,
          0,
          0,
          "dir",
          0,
          "rwx--x--x",
          now,
          now,
          "{}",
          "{}",
          1,
        );
      }
      if ((await this.ctx.storage.getAlarm()) === null)
        await this.ctx.storage.setAlarm(Date.now() + RECONCILE_INTERVAL_MS);
    });
  }

  private readMultipart(index: number) {
    const [row] = this.ctx.storage.sql
      .exec<{ uploadId: string; parts: string }>(
        `SELECT uploadId, parts FROM multipart_uploads WHERE inode = ?`,
        index,
      )
      .toArray();
    if (!row) return null;
    const stored = JSON.parse(row.parts) as
      MultipartUpload["parts"] | Pick<MultipartUpload, "partSize" | "parts">;
    return {
      uploadId: row.uploadId,
      partSize: Array.isArray(stored)
        ? (stored[0]?.size ?? 0)
        : stored.partSize,
      parts: Array.isArray(stored) ? stored : stored.parts,
    };
  }

  configure(store: ObjectStoreConfig) {
    this.ctx.storage.sql.exec(
      `INSERT INTO meta (key, value) VALUES ('store', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
      JSON.stringify(store),
    );
  }

  allocate({
    kind,
    permission,
    uid,
    gid,
  }: {
    kind: "file" | "dir";
    permission: Permission;
    uid: number;
    gid: number;
  }) {
    const now = Date.now();
    this.ctx.storage.sql.exec(
      `INSERT INTO inodes (uid, gid, kind, size, permission, accessTime, modifiedTime, xattrs, namespace, version) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
      uid,
      gid,
      kind,
      0,
      permission,
      now,
      now,
      "{}",
      kind === "dir" ? "{}" : null,
      1,
    );
    const { idx } = this.ctx.storage.sql
      .exec<{ idx: number }>(`SELECT last_insert_rowid() as idx`)
      .toArray()[0];
    return this.get(idx)[0];
  }

  get(query: number | Inode["kind"]) {
    const column = typeof query === "number" ? "idx" : "kind";
    return this.ctx.storage.sql
      .exec(`SELECT * FROM inodes WHERE ${column} = ?`, query)
      .toArray() as InodeRow[];
  }

  async beginWrite(
    index: number,
    { size, offset, reset }: { size: number; offset: number; reset: boolean },
  ) {
    const token = crypto.randomUUID();
    const { promise, resolve } = Promise.withResolvers<void>();
    const timer = setTimeout(() => this.endWrite(index, token), 600_000);
    this.active.set(token, {
      index,
      promise,
      done: () => {
        clearTimeout(timer);
        resolve();
      },
    });
    this.ctx.waitUntil(promise);

    try {
      const key = `content/${index}`;
      const [meta] = this.ctx.storage.sql
        .exec<{ value: string }>(`SELECT value FROM meta WHERE key = 'store'`)
        .toArray();
      if (!meta) throw new InternalError("store not configured");
      const store = createObjectStore(
        JSON.parse(meta.value) as ObjectStoreConfig,
      );
      let upload = this.readMultipart(index);
      if (reset && upload) {
        await store.multipart?.abort(key, upload.uploadId).catch(() => {});
        this.ctx.storage.sql.exec(
          `DELETE FROM multipart_uploads WHERE inode = ?`,
          index,
        );
        upload = null;
      }
      if (
        !store.multipart ||
        (size < store.multipart.minPartSize && offset === 0)
      )
        return { token, upload: null };

      if (offset === 0) {
        if (!upload) {
          const created = await store.multipart.create(key);
          this.ctx.storage.sql.exec(
            `INSERT OR IGNORE INTO multipart_uploads (inode, uploadId, parts) VALUES (?, ?, ?)`,
            index,
            created.uploadId,
            JSON.stringify({ partSize: size, parts: [] }),
          );
          upload = this.readMultipart(index)!;
          if (upload.uploadId !== created.uploadId)
            await store.multipart.abort(key, created.uploadId).catch(() => {});
        }
      } else {
        for (
          let wait = 50, deadline = Date.now() + 10_000;
          !upload;
          wait = Math.min(wait * 2, 1000)
        ) {
          if (Date.now() >= deadline)
            throw new InternalError(`multipart ${index} was not started`);
          await delay(wait);
          upload = this.readMultipart(index);
        }
        if (offset % upload.partSize !== 0 || size > upload.partSize)
          throw new InternalError(`invalid multipart offset ${offset}`);
      }
      return {
        token,
        upload: { uploadId: upload.uploadId, partSize: upload.partSize },
      };
    } catch (err) {
      this.endWrite(index, token);
      throw err;
    }
  }

  endWrite(
    index: number,
    token: string,
    part?: MultipartUpload["parts"][number],
  ) {
    try {
      if (part) {
        const upload = this.readMultipart(index);
        if (!upload) throw new InternalError(`multipart ${index} not found`);
        this.ctx.storage.sql.exec(
          `UPDATE multipart_uploads SET parts = ? WHERE inode = ?`,
          JSON.stringify({
            partSize: upload.partSize,
            parts: [
              ...upload.parts.filter((p) => p.partNumber !== part.partNumber),
              part,
            ],
          }),
          index,
        );
      }
    } finally {
      const entry = this.active.get(token);
      if (entry) {
        entry.done();
        this.active.delete(token);
      }
    }
  }

  async completeMultipart(index: number) {
    while (true) {
      const pending = [...this.active.values()].filter(
        (e) => e.index === index,
      );
      if (pending.length === 0) break;
      await Promise.all(pending.map((e) => e.promise));
    }
    const upload = this.readMultipart(index);
    if (!upload) return;
    const [record] = this.get(index);
    if (!record) throw new InternalError(`inode ${index} not found`);
    const key = `content/${index}`;
    const [meta] = this.ctx.storage.sql
      .exec<{ value: string }>(`SELECT value FROM meta WHERE key = 'store'`)
      .toArray();
    if (!meta) throw new InternalError("store not configured");
    const store = createObjectStore(
      JSON.parse(meta.value) as ObjectStoreConfig,
    );
    if (!store.multipart)
      throw new InternalError(`multipart not supported for ${index}`);
    const parts = [...upload.parts].sort((a, b) => a.partNumber - b.partNumber);
    const size = parts.reduce((total, p) => total + p.size, 0);
    if (size !== record.size || parts.some((p, i) => p.partNumber !== i + 1))
      throw new InternalError(`multipart ${index} is missing confirmed bytes`);
    if (parts.length === 0) {
      await store.multipart.abort(key, upload.uploadId).catch(() => {});
    } else {
      try {
        await store.multipart.complete(
          key,
          upload.uploadId,
          parts.map(({ partNumber, etag }) => ({ partNumber, etag })),
        );
      } catch (err) {
        if ((await store.head(key))?.size !== size) throw err;
      }
    }
    this.ctx.storage.sql.exec(
      `DELETE FROM multipart_uploads WHERE inode = ?`,
      index,
    );
  }

  compareExchange(
    compare: readonly (readonly [index: number, version: number])[],
    exchange: readonly Omit<InodeRow, "version">[],
  ) {
    this.ctx.storage.transactionSync(() => {
      const { sql } = this.ctx.storage;
      for (const [index, version] of compare) {
        const [row] = sql
          .exec<{ version: number }>(
            `SELECT version FROM inodes WHERE idx = ?`,
            index,
          )
          .toArray();
        if (row?.version !== version)
          throw new ConflictError(`inode ${index} version conflict`);
      }
      for (const inode of exchange) {
        sql.exec(
          `UPDATE inodes SET uid = ?, gid = ?, kind = ?, size = ?, permission = ?, accessTime = ?, modifiedTime = ?, xattrs = ?, namespace = ?, version = version + 1 WHERE idx = ?`,
          inode.uid,
          inode.gid,
          inode.kind,
          inode.size,
          inode.permission,
          inode.accessTime,
          inode.modifiedTime,
          inode.xattrs,
          inode.namespace,
          inode.idx,
        );
      }
    });
  }

  async alarm() {
    await this.ctx.storage.setAlarm(Date.now() + RECONCILE_INTERVAL_MS);
    const { sql } = this.ctx.storage;
    const [meta] = sql
      .exec<{ value: string }>(`SELECT value FROM meta WHERE key = 'store'`)
      .toArray();
    if (!meta) return;
    const store = createObjectStore(
      JSON.parse(meta.value) as ObjectStoreConfig,
    );
    const reachable = new Set(
      sql
        .exec<{ idx: number }>(
          `WITH RECURSIVE reachable(idx) AS (
             SELECT ?
             UNION
             SELECT json_each.value
             FROM reachable
             JOIN inodes ON inodes.idx = reachable.idx
             JOIN json_each(inodes.namespace)
             WHERE inodes.kind = 'dir'
           )
           SELECT idx FROM reachable`,
          ROOT_INDEX,
        )
        .toArray()
        .map((r) => r.idx),
    );
    const garbage = sql
      .exec<{ idx: number }>(`SELECT idx FROM inodes`)
      .toArray()
      .map((r) => r.idx)
      .filter((idx) => !reachable.has(idx));

    if (garbage.length > 0) {
      await Promise.all(
        garbage.map(async (idx) => {
          const upload = this.readMultipart(idx);
          if (upload)
            await store.multipart
              ?.abort(`content/${idx}`, upload.uploadId)
              .catch((err) =>
                console.warn("Multipart cleanup failed", idx, err),
              );
        }),
      );
      await store.delete(garbage.map((idx) => `content/${idx}`));
      for (let i = 0; i < garbage.length; i += 100) {
        const batch = garbage.slice(i, i + 100);
        const placeholders = batch.map(() => "?").join(",");
        sql.exec(
          `DELETE FROM multipart_uploads WHERE inode IN (${placeholders})`,
          ...batch,
        );
        sql.exec(`DELETE FROM inodes WHERE idx IN (${placeholders})`, ...batch);
      }
    }

    for (const { inode } of sql.exec<{ inode: number }>(
      `SELECT inode FROM multipart_uploads`,
    )) {
      if (
        reachable.has(inode) &&
        ![...this.active.values()].some((e) => e.index === inode)
      ) {
        await this.completeMultipart(inode).catch((err) =>
          console.warn("Multipart reconcile failed", inode, err),
        );
      }
    }
  }
}
