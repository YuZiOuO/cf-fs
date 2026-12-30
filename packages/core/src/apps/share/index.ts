import { onError, os } from "@orpc/server";
import { RPCHandler } from "@orpc/server/fetch";
import { env } from "cloudflare:workers";
import { Hono } from "hono";
import { sign } from "hono/jwt";
import { randomInt } from "node:crypto";
import { join, resolve } from "node:path/posix";
import { FsError } from "../../fs/errors";
import type { Cred, VirtualFileSystem } from "../../fs/interface";
import { shareErrors, shareSchemas } from "./schema";

const prefix = "cf-fs-share:";

async function collectGids(
  fs: VirtualFileSystem,
  path: string,
  groups: Set<number>,
  inheritedGid?: number,
) {
  const stat = await fs.userOperations.stat(path);
  let gid = stat.gid;
  if (gid === 0) {
    gid = inheritedGid ?? randomInt(65535, 0xffffffff);
    await fs.userOperations.chown(path, -1, gid);
  }
  groups.add(gid);
  if (stat.kind === "dir")
    for (const name of await fs.userOperations.readdir(path))
      await collectGids(fs, join(path, name), groups, gid);
}

const procedure = os
  .$context<{ fs: VirtualFileSystem; cred: Cred }>()
  .errors(shareErrors)
  .use(async ({ context, next, errors }) => {
    if (context.cred.uid !== 0)
      throw errors.EACCES({ message: "Permission denied" });
    try {
      return await next();
    } catch (err) {
      if (err instanceof FsError) {
        const make = errors[err.name as keyof typeof errors];
        if (make) throw make({ message: err.message });
      }
      throw err;
    }
  });

export const router = {
  create: procedure
    .input(shareSchemas.create.input)
    .output(shareSchemas.create.output)
    .handler(async ({ context: { fs }, input }) => {
      const paths = [...new Set(input.paths.map((p) => resolve("/", p)))];
      const groups = new Set<number>();
      for (const path of paths) await collectGids(fs, path, groups);
      const exp = Math.floor(Date.now() / 1000) + input.ttl;
      if (!input.unlisted) {
        await fs.userOperations.setXAttr(
          "/",
          `${prefix}${crypto.randomUUID()}`,
          JSON.stringify({ paths, exp }),
        );
      }
      const token = await sign(
        { uid: 65534, gid: 65534, groups: [...groups], exp },
        env.SIGNING_KEY,
        "HS256",
      );
      return { token, exp };
    }),
  list: procedure
    .output(shareSchemas.list.output)
    .handler(async ({ context: { fs } }) => {
      const now = Math.floor(Date.now() / 1000);
      const attrs = await fs.userOperations.listXAttrs("/");
      const active: Array<{ paths: string[]; exp: number }> = [];
      for (const [key, value] of Object.entries(attrs)) {
        if (!key.startsWith(prefix)) continue;
        const record = JSON.parse(value) as { paths: string[]; exp: number };
        if (record.exp <= now) {
          await fs.userOperations.deleteXAttr("/", key);
          continue;
        }
        active.push(record);
      }
      return active.sort((a, b) => b.exp - a.exp);
    }),
};

export default new Hono<{
  Variables: { cred: Cred; fs: VirtualFileSystem };
}>().all(
  "*",
  ((handler) => async (c) => {
    const { matched, response } = await handler.handle(c.req.raw, {
      prefix: "/__cf_fs/share",
      context: { fs: c.get("fs"), cred: c.get("cred") },
    });
    return matched ? response : c.notFound();
  })(
    new RPCHandler(router, {
      interceptors: [onError((error) => console.error(error))],
    }),
  ),
);
