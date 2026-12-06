import { zValidator } from "@hono/zod-validator";
import { Hono } from "hono";
import { resolve as resolvePath } from "node:path/posix";
import { z } from "zod";
import {
  createFileSystem,
  EBUSY,
  EEXIST,
  EINVAL,
  ENOENT,
  ENOTDIR,
} from "../../fs";

const mounts = new Hono<{ Bindings: CloudflareBindings }>()
  .get("/", async (c) => {
    const records = await createFileSystem(c.env).listMounts();
    return c.json(
      records.map(({ path, config }) => ({
        path,
        config:
          config.type === "s3"
            ? (({ accessKeySecret, ...rest }) => rest)(config)
            : config,
      })),
    );
  })
  .post(
    "/",
    zValidator(
      "json",
      z.object({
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
    ),
    async (c) => {
      const { path, config } = c.req.valid("json");
      const fs = createFileSystem(c.env);
      await fs.mount(path, config).catch(async (err) => {
        if (!(err instanceof ENOENT)) throw err;
        const parts = resolvePath("/", path).split("/").filter(Boolean);
        for (let i = 1; i <= parts.length; i++)
          await fs.userOperations
            .mkdir(`/${parts.slice(0, i).join("/")}`)
            .catch((e) => {
              if (!(e instanceof EEXIST)) throw e;
            });
        await fs.mount(path, config);
      });
      return c.body(null, 204);
    },
  )
  .delete(
    "/",
    zValidator("query", z.object({ path: z.string().min(1) })),
    async (c) => {
      await createFileSystem(c.env).umount2(c.req.valid("query").path, 2);
      return c.body(null, 204);
    },
  )
  .all("*", (c) => c.notFound())
  .onError((err, c) => {
    if (err instanceof EINVAL) return c.text(err.message, 400);
    if (err instanceof ENOENT) return c.text(err.message, 404);
    if (err instanceof ENOTDIR || err instanceof EBUSY)
      return c.text(err.message, 409);
    throw err;
  });

export type MountsAppType = typeof mounts;
export default mounts;
