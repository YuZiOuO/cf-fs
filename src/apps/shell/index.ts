import { zValidator } from "@hono/zod-validator";
import { Hono } from "hono";
import { convert } from "unix-permissions";
import { z } from "zod";
import { FsError } from "../../fs/errors";
import type { VirtualFileSystem } from "../../fs/interface";
import {
  cp,
  findmnt,
  ls,
  mkdir,
  mount,
  mv,
  rm,
  ShellError,
  touch,
  umount,
} from "../../shell";

export const shellSchemas = {
  ls: z.object({ path: z.string().min(1) }),
  lsEntry: z.object({
    name: z.string(),
    kind: z.enum(["file", "dir"]),
    size: z.number(),
    permission: z.number(),
    modifiedTime: z.number(),
  }),
  mkdir: z.object({
    path: z.string().min(1),
    recursive: z.boolean().optional(),
  }),
  touch: z.object({ path: z.string().min(1) }),
  cp: z.object({
    from: z.string().min(1),
    to: z.string().min(1),
    recursive: z.boolean().optional(),
  }),
  rm: z.object({
    path: z.string().min(1),
    recursive: z.boolean().optional(),
  }),
  mv: z.object({ from: z.string().min(1), to: z.string().min(1) }),
  mount: z.object({
    path: z.string().min(1),
    config: z.discriminatedUnion("type", [
      z.object({
        type: z.literal("r2"),
        binding: z.string().min(1),
      }),
      z.object({
        type: z.literal("s3"),
        endpoint: z.url(),
        bucket: z.string().min(1),
        accessKeyId: z.string().min(1),
        accessKeySecret: z.string().min(1),
        region: z.string().min(1).optional(),
      }),
    ]),
  }),
  umount: z.object({ path: z.string().min(1) }),
};

const shell = new Hono<{ Variables: { fs: VirtualFileSystem } }>()
  .post("/ls", zValidator("json", shellSchemas.ls), async (c) => {
    const { path } = c.req.valid("json");
    const entries = await ls(c.get("fs"), path);
    return c.json(
      entries.map((entry) => ({
        ...entry,
        permission: convert.number(entry.permission),
      })),
    );
  })
  .post("/mkdir", zValidator("json", shellSchemas.mkdir), async (c) => {
    const { path, recursive } = c.req.valid("json");
    await mkdir(c.get("fs"), path, { recursive });
    return c.body(null, 204);
  })
  .post("/touch", zValidator("json", shellSchemas.touch), async (c) => {
    const { path } = c.req.valid("json");
    await touch(c.get("fs"), path);
    return c.body(null, 204);
  })
  .post("/cp", zValidator("json", shellSchemas.cp), async (c) => {
    const { from, to, recursive } = c.req.valid("json");
    await cp(c.get("fs"), from, to, { recursive });
    return c.body(null, 204);
  })
  .post("/rm", zValidator("json", shellSchemas.rm), async (c) => {
    const { path, recursive } = c.req.valid("json");
    await rm(c.get("fs"), path, { recursive });
    return c.body(null, 204);
  })
  .post("/mv", zValidator("json", shellSchemas.mv), async (c) => {
    const { from, to } = c.req.valid("json");
    await mv(c.get("fs"), from, to);
    return c.body(null, 204);
  })
  .post("/findmnt", async (c) => c.json(await findmnt(c.get("fs"))))
  .post("/mount", zValidator("json", shellSchemas.mount), async (c) => {
    const { path, config } = c.req.valid("json");
    await mount(c.get("fs"), path, config);
    return c.body(null, 204);
  })
  .post("/umount", zValidator("json", shellSchemas.umount), async (c) => {
    const { path } = c.req.valid("json");
    await umount(c.get("fs"), path);
    return c.body(null, 204);
  })
  .all("*", (c) => c.notFound())
  .onError((err, c) => {
    if (err instanceof FsError || err instanceof ShellError)
      return c.json({ code: err.name, message: err.message }, 400);
    throw err;
  });

export type ShellAppType = typeof shell;
export default shell;
