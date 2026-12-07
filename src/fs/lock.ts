import { DurableObject } from "cloudflare:workers";
import { EIO } from "./errors";

export const LOCK_TTL_MS = 20_000;

export class LockManager extends DurableObject {
  constructor(ctx: DurableObjectState, env: CloudflareBindings) {
    super(ctx, env);
    void this.ctx.blockConcurrencyWhile(async () => {
      const { sql } = this.ctx.storage;
      const columns = sql.exec("PRAGMA table_info(inode_locks)").toArray();
      if (columns.length > 0 && !columns.some(({ name }) => name === "sbId")) {
        sql.exec("DROP TABLE inode_locks");
      }
      sql.exec(`
        CREATE TABLE IF NOT EXISTS inode_locks (
          sbId TEXT NOT NULL,
          idx INTEGER NOT NULL,
          lockToken TEXT NOT NULL,
          expires INTEGER NOT NULL,
          PRIMARY KEY (sbId, idx)
        )
      `);
      if ((await this.ctx.storage.getAlarm()) === null)
        await this.ctx.storage.setAlarm(Date.now() + 24 * 60 * 60 * 1000);
    });
  }

  async alarm() {
    await this.ctx.storage.setAlarm(Date.now() + 24 * 60 * 60 * 1000);
    this.ctx.storage.sql.exec(
      "DELETE FROM inode_locks WHERE expires <= ?",
      Date.now(),
    );
  }

  tryLock(sbId: string, index: number, lockToken: string) {
    const now = Date.now();
    const { rowsWritten } = this.ctx.storage.sql.exec(
      `INSERT INTO inode_locks (sbId, idx, lockToken, expires) VALUES (?, ?, ?, ?)
       ON CONFLICT(sbId, idx) DO UPDATE SET lockToken = excluded.lockToken, expires = excluded.expires
       WHERE inode_locks.expires <= ? OR inode_locks.lockToken = excluded.lockToken`,
      sbId,
      index,
      lockToken,
      now + LOCK_TTL_MS,
      now,
    );
    return rowsWritten === 1;
  }

  renew(sbId: string, index: number, lockToken: string) {
    const { rowsWritten } = this.ctx.storage.sql.exec(
      "UPDATE inode_locks SET expires = ? WHERE sbId = ? AND idx = ? AND lockToken = ?",
      Date.now() + LOCK_TTL_MS,
      sbId,
      index,
      lockToken,
    );
    if (rowsWritten !== 1)
      throw new EIO(`inode ${sbId}:${index} is not locked by ${lockToken}`);
  }

  unlock(sbId: string, index: number, lockToken: string) {
    const { rowsWritten } = this.ctx.storage.sql.exec(
      "DELETE FROM inode_locks WHERE sbId = ? AND idx = ? AND lockToken = ?",
      sbId,
      index,
      lockToken,
    );
    if (rowsWritten !== 1)
      throw new EIO(`inode ${sbId}:${index} is not locked by ${lockToken}`);
  }
}
