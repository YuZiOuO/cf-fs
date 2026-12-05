import { DurableObject } from "cloudflare:workers";
import { constants } from "node:fs";
import { setTimeout as delay } from "node:timers/promises";
import type { Inode, SuperBlock as ISuperBlock } from "./interface";
import {
  ConflictError,
  AlreadyExistsError,
  InternalError,
  NotFoundError,
  rethrow,
} from "./errors";
import { Permission } from "unix-permissions";

const ROOT_INDEX = 0;
const RECONCILE_INTERVAL_MS = 3 * 60 * 60 * 1000;
const MIN_MULTIPART_PART_SIZE = 5 * 1024 * 1024;

type InodeRow = {
  idx: number;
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
  parts: (R2UploadedPart & { size: number })[];
};

export class R2SuperBlockState extends DurableObject {
  private active = new Map<number, Map<string, () => void>>();

  constructor(ctx: DurableObjectState, env: CloudflareBindings) {
    super(ctx, env);
    void this.ctx.blockConcurrencyWhile(async () => {
      this.ctx.storage.sql.exec(`
                CREATE TABLE IF NOT EXISTS inodes (
                    idx INTEGER PRIMARY KEY,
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
      this.ctx.storage.sql.exec(`
                CREATE TABLE IF NOT EXISTS multipart_uploads (
                    inode INTEGER PRIMARY KEY,
                    uploadId TEXT NOT NULL,
                    parts TEXT NOT NULL
                )
            `);
      const root = this.ctx.storage.sql
        .exec(`SELECT idx FROM inodes WHERE idx = ?`, ROOT_INDEX)
        .toArray();
      if (root.length === 0) {
        const now = Date.now();
        this.ctx.storage.sql.exec(
          `INSERT INTO inodes (idx, kind, size, permission, accessTime, modifiedTime, xattrs, namespace, version) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
          ROOT_INDEX,
          "dir",
          0,
          "rwxr-xr-x",
          now,
          now,
          "{}",
          "{}",
          1,
        );
      }
      const alarm = await this.ctx.storage.getAlarm();
      if (alarm === null) {
        await this.ctx.storage.setAlarm(Date.now() + RECONCILE_INTERVAL_MS);
      }
    });
  }

  allocate(kind: "file" | "dir", permission: Permission): InodeRow {
    const now = Date.now();
    this.ctx.storage.sql.exec(
      `INSERT INTO inodes (kind, size, permission, accessTime, modifiedTime, xattrs, namespace, version) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
      kind,
      0,
      permission,
      now,
      now,
      "{}",
      kind === "dir" ? "{}" : null,
      1,
    );
    const result = this.ctx.storage.sql
      .exec(`SELECT last_insert_rowid() as idx`)
      .toArray()[0];
    return this.get(result.idx as number)!;
  }

  get(idx: number): InodeRow | null {
    const result = this.ctx.storage.sql
      .exec(`SELECT * FROM inodes WHERE idx = ?`, idx)
      .toArray();
    return (result[0] as InodeRow | undefined) ?? null;
  }

  getAll() {
    return this.ctx.storage.sql
      .exec(`SELECT * FROM inodes`)
      .toArray() as InodeRow[];
  }

  private readMultipart(index: number): MultipartUpload | null {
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

  async beginMultipart(
    index: number,
    { size, offset, reset }: { size: number; offset: number; reset: boolean },
  ): Promise<{ token: string; upload: MultipartUpload | null }> {
    const token = crypto.randomUUID();
    const active = this.active.get(index) ?? new Map<string, () => void>();
    this.ctx.waitUntil(
      new Promise<void>((resolve) => {
        const timer = setTimeout(
          () => this.endMultipart(index, token),
          600_000,
        );
        active.set(token, () => {
          clearTimeout(timer);
          resolve();
        });
      }),
    );
    this.active.set(index, active);

    try {
      const key = `content/${index}`;
      let upload = this.readMultipart(index);
      if (reset && upload) {
        await this.env.BUCKET.resumeMultipartUpload(key, upload.uploadId)
          .abort()
          .catch(() => {});
        this.ctx.storage.sql.exec(
          `DELETE FROM multipart_uploads WHERE inode = ?`,
          index,
        );
        upload = null;
      }
      if (size < MIN_MULTIPART_PART_SIZE && offset === 0)
        return { token, upload: null };

      if (offset === 0) {
        if (!upload) {
          const created = await this.env.BUCKET.createMultipartUpload(key);
          this.ctx.storage.sql.exec(
            `INSERT OR IGNORE INTO multipart_uploads (inode, uploadId, parts) VALUES (?, ?, ?)`,
            index,
            created.uploadId,
            JSON.stringify({ partSize: size, parts: [] }),
          );
          upload = this.readMultipart(index)!;
          if (upload.uploadId !== created.uploadId)
            await created.abort().catch(() => {});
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
      return { token, upload };
    } catch (error) {
      this.endMultipart(index, token);
      throw error;
    }
  }

  endMultipart(
    index: number,
    token: string,
    part?: R2UploadedPart & { size: number },
  ): void {
    try {
      if (part) {
        const upload = this.readMultipart(index);
        if (!upload) throw new NotFoundError(`multipart ${index}`);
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
      const active = this.active.get(index);
      if (active?.has(token)) {
        active.get(token)!();
        active.delete(token);
        if (active.size === 0) this.active.delete(index);
      }
    }
  }

  async finishMultipart(index: number): Promise<void> {
    const upload = this.readMultipart(index);
    if (!upload) return;
    if (this.active.has(index))
      throw new ConflictError("multipart upload in progress");
    const record = this.get(index);
    if (!record) throw new NotFoundError(`inode ${index}`);
    const key = `content/${index}`;
    const multipart = this.env.BUCKET.resumeMultipartUpload(
      key,
      upload.uploadId,
    );
    const parts = [...upload.parts].sort((a, b) => a.partNumber - b.partNumber);
    const size = parts.reduce((total, part) => total + part.size, 0);
    if (
      size !== record.size ||
      parts.some((part, i) => part.partNumber !== i + 1)
    ) {
      throw new InternalError(`multipart ${index} is missing confirmed bytes`);
    }
    if (parts.length === 0) {
      await multipart.abort().catch(() => {});
    } else {
      try {
        await multipart.complete(
          parts.map(({ partNumber, etag }) => ({ partNumber, etag })),
        );
      } catch (error) {
        const current = await this.env.BUCKET.head(key);
        if (current?.size !== size) throw error;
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
  ): void {
    this.ctx.storage.transactionSync(() => {
      const { sql } = this.ctx.storage;
      for (const [index, version] of compare) {
        const [row] = sql
          .exec<{ version: number }>(
            `SELECT version FROM inodes WHERE idx = ?`,
            index,
          )
          .toArray();
        if (row?.version !== version) {
          throw new ConflictError(`inode ${index} version conflict`);
        }
      }
      for (const inode of exchange) {
        sql.exec(
          `UPDATE inodes SET kind = ?, size = ?, permission = ?, accessTime = ?, modifiedTime = ?, xattrs = ?, namespace = ?, version = version + 1 WHERE idx = ?`,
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

  async alarm(): Promise<void> {
    await this.ctx.storage.setAlarm(Date.now() + RECONCILE_INTERVAL_MS);

    const reachableRows = this.ctx.storage.sql
      .exec(
        `
            WITH RECURSIVE reachable(idx) AS (
                SELECT ?
                UNION
                SELECT json_each.value
                FROM reachable
                JOIN inodes ON inodes.idx = reachable.idx
                JOIN json_each(inodes.namespace)
                WHERE inodes.kind = 'dir'
            )
            SELECT idx FROM reachable
        `,
        ROOT_INDEX,
      )
      .toArray();
    const reachable = new Set(reachableRows.map((row) => row.idx as number));

    const allRows = this.ctx.storage.sql
      .exec(`SELECT idx FROM inodes`)
      .toArray();
    const garbage = allRows
      .map((row) => row.idx as number)
      .filter((idx) => !reachable.has(idx));

    if (garbage.length > 0) {
      for (const index of garbage) {
        const upload = this.readMultipart(index);
        if (upload) {
          await this.env.BUCKET.resumeMultipartUpload(
            `content/${index}`,
            upload.uploadId,
          )
            .abort()
            .catch((error) =>
              console.warn("Multipart cleanup failed", index, error),
            );
        }
      }
      const r2Keys = garbage.map((idx) => `content/${idx}`);
      for (let i = 0; i < r2Keys.length; i += 1000) {
        await this.env.BUCKET.delete(r2Keys.slice(i, i + 1000));
      }
      for (let i = 0; i < garbage.length; i += 100) {
        const batch = garbage.slice(i, i + 100);
        const placeholders = batch.map(() => "?").join(",");
        this.ctx.storage.sql.exec(
          `DELETE FROM multipart_uploads WHERE inode IN (${placeholders})`,
          ...batch,
        );
        this.ctx.storage.sql.exec(
          `DELETE FROM inodes WHERE idx IN (${placeholders})`,
          ...batch,
        );
      }
    }

    for (const { inode } of this.ctx.storage.sql.exec<{ inode: number }>(
      `SELECT inode FROM multipart_uploads`,
    )) {
      if (reachable.has(inode) && !this.active.has(inode)) {
        await this.finishMultipart(inode).catch((error) =>
          console.warn("Multipart reconcile failed", inode, error),
        );
      }
    }
  }
}

export class R2SuperBlock implements ISuperBlock {
  private snapshot?: Promise<Map<number, InodeRow>>;

  constructor(
    private state: DurableObjectStub<R2SuperBlockState>,
    private bucket: R2Bucket,
  ) {}

  async createInode<K extends Inode["kind"]>(
    kind: K,
    permission: Permission,
  ): Promise<{ inode: Extract<Inode, { kind: K }>; readonly version: number }> {
    try {
      const record = await this.state.allocate(kind, permission);
      this.snapshot = this.snapshot?.then((rows) =>
        rows.set(record.idx, record),
      );
      return {
        inode: this.materialize(record) as Extract<Inode, { kind: K }>,
        version: record.version,
      };
    } catch (err) {
      rethrow(err);
    }
  }

  async getInode(
    i: number,
  ): Promise<{ inode: Inode; readonly version: number }> {
    try {
      const snapshot = await (this.snapshot ??= this.state
        .getAll()
        .then((rows) => new Map(rows.map((row) => [row.idx, row]))));
      const cached = snapshot.get(i);
      const record = cached?.kind === "file" ? await this.state.get(i) : cached;
      if (!record) throw new NotFoundError(`inode ${i}`);
      snapshot.set(i, record);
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
  }): Promise<void> {
    try {
      await this.state.compareExchange(
        compare,
        exchange.map((inode) => ({
          idx: inode.index,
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
              ? JSON.stringify(Object.fromEntries(inode.namespace))
              : null,
        })),
      );
    } catch (err) {
      rethrow(err);
    } finally {
      this.snapshot = undefined;
    }
  }

  private materialize(record: InodeRow): Inode {
    const xattrs = new Map(
      Object.entries(JSON.parse(record.xattrs) as Record<string, string>),
    );
    const base = {
      index: record.idx,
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
      return {
        ...base,
        kind: "file",
        fileOperations: {
          read: async (offset?: number, length?: number) => {
            try {
              await this.state.finishMultipart(record.idx);
              if (record.size === 0 || (length !== undefined && length <= 0))
                return new Response().body!;
              const obj = await this.bucket.get(key, {
                range:
                  offset !== undefined
                    ? { offset, length }
                    : length !== undefined
                      ? { length }
                      : undefined,
              });
              return obj?.body ?? new Response().body!;
            } catch (err) {
              rethrow(err);
            }
          },
          splice: async (
            data: ReadableStream<Uint8Array>,
            size: number,
            offset = 0,
            flags = 0,
          ) => {
            try {
              const reset =
                Boolean(flags & constants.O_TRUNC) ||
                (offset === 0 && size < MIN_MULTIPART_PART_SIZE);
              const { token, upload } = await this.state.beginMultipart(
                record.idx,
                { size, offset, reset },
              );
              let part: (R2UploadedPart & { size: number }) | undefined;
              try {
                if (!upload) {
                  if (size === 0) {
                    if (!(await this.bucket.put(key, new Uint8Array())))
                      throw new InternalError(`failed to write ${key}`);
                  } else {
                    const { readable, writable } = new FixedLengthStream(size);
                    const [put] = await Promise.all([
                      this.bucket.put(key, readable),
                      data.pipeTo(writable),
                    ]);
                    if (!put) throw new InternalError(`failed to write ${key}`);
                  }
                } else {
                  const partNumber = offset / upload.partSize + 1;
                  const multipart = this.bucket.resumeMultipartUpload(
                    key,
                    upload.uploadId,
                  );
                  const { readable, writable } = new FixedLengthStream(size);
                  const [uploaded] = await Promise.all([
                    multipart.uploadPart(partNumber, readable),
                    data.pipeTo(writable),
                  ]);
                  part = { ...uploaded, size };
                }
                return size;
              } finally {
                await this.state.endMultipart(record.idx, token, part);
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
      namespace,
      namespaceOperations: {
        lookup: (name) => namespace.get(name) ?? null,
        create: (dentry, inode) => {
          if (namespace.has(dentry)) throw new AlreadyExistsError(dentry);
          namespace.set(dentry, inode);
        },
        delete: (dentry) => {
          if (!namespace.delete(dentry)) throw new NotFoundError(dentry);
        },
      },
    };
  }
}
