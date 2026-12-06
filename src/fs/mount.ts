import { DurableObject } from "cloudflare:workers";
import type { Dentry, MountConfig } from "../drivers";
import { isWithin } from "../path";
import { EBUSY, ENOENT } from "./errors";
import type { MountRecord } from "./interface";

export class MountManager extends DurableObject {
  constructor(ctx: DurableObjectState, env: CloudflareBindings) {
    super(ctx, env);
    void this.ctx.blockConcurrencyWhile(async () => {
      this.ctx.storage.sql.exec(`
        CREATE TABLE IF NOT EXISTS mounts (
          path TEXT PRIMARY KEY,
          config TEXT NOT NULL
        )
      `);
    });
  }

  list(): MountRecord[] {
    return this.ctx.storage.sql
      .exec<{ path: string; config: string }>("SELECT path, config FROM mounts")
      .toArray()
      .map(({ path, config }) => ({ path, config: JSON.parse(config) }));
  }

  mount(path: Dentry, config: MountConfig) {
    const inserted = this.ctx.storage.sql
      .exec(
        "INSERT INTO mounts (path, config) VALUES (?, ?) ON CONFLICT(path) DO NOTHING RETURNING path",
        path,
        JSON.stringify(config),
      )
      .toArray();
    if (inserted.length === 0) throw new EBUSY(path);
  }

  umount(path: Dentry) {
    const { sql } = this.ctx.storage;
    if (
      sql
        .exec<{ path: string }>("SELECT path FROM mounts WHERE path != ?", path)
        .toArray()
        .some((m) => isWithin(m.path, path))
    ) {
      throw new EBUSY(path);
    }
    const deleted = sql
      .exec("DELETE FROM mounts WHERE path = ? RETURNING path", path)
      .toArray();
    if (deleted.length === 0) throw new ENOENT(path);
  }
}
