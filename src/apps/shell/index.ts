import { onError, os } from "@orpc/server";
import { RPCHandler } from "@orpc/server/fetch";
import { env } from "cloudflare:workers";
import { Hono } from "hono";
import { sign } from "hono/jwt";
import { convert } from "unix-permissions";
import { FsError } from "../../fs/errors";
import type { Cred, VirtualFileSystem } from "../../fs/interface";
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
import { shellErrors, shellSchemas } from "./schema";

export { shellErrors, shellSchemas } from "./schema";

const procedure = os
  .$context<{ fs: VirtualFileSystem; cred: Cred }>()
  .errors(shellErrors)
  .use(async ({ next, errors }) => {
    try {
      return await next();
    } catch (err) {
      if (err instanceof FsError) {
        const make = errors[err.name as keyof typeof errors];
        if (make) throw make({ message: err.message });
      }
      if (err instanceof ShellError)
        throw errors.SHELL_ERROR({ message: err.message });
      throw err;
    }
  });

export const router = {
  su: procedure
    .input(shellSchemas.su.input)
    .output(shellSchemas.su.output)
    .handler(async ({ context, input, errors }) => {
      if (context.cred.uid !== 0)
        throw errors.EACCES({ message: "Permission denied" });
      const exp = Math.floor(Date.now() / 1000) + input.ttl;
      const token = await sign(
        { uid: input.uid, gid: input.gid, groups: input.groups, exp },
        env.SIGNING_KEY,
        "HS256",
      );
      return { token, exp };
    }),
  chown: procedure
    .input(shellSchemas.chown.input)
    .handler(({ context, input }) =>
      context.fs.userOperations.chown(input.path, input.uid, input.gid),
    ),
  chmod: procedure
    .input(shellSchemas.chmod.input)
    .handler(({ context, input }) =>
      context.fs.userOperations.chmod(input.path, convert.stat(input.mode)),
    ),
  ls: procedure
    .input(shellSchemas.ls.input)
    .handler(async ({ context, input }) =>
      (await ls(context.fs, input.path)).map((entry) => ({
        ...entry,
        permission: convert.number(entry.permission),
      })),
    ),
  mkdir: procedure
    .input(shellSchemas.mkdir.input)
    .handler(({ context, input }) =>
      mkdir(context.fs, input.path, { recursive: input.recursive }),
    ),
  touch: procedure
    .input(shellSchemas.touch.input)
    .handler(({ context, input }) => touch(context.fs, input.path)),
  cp: procedure
    .input(shellSchemas.cp.input)
    .handler(({ context, input }) =>
      cp(context.fs, input.from, input.to, { recursive: input.recursive }),
    ),
  rm: procedure
    .input(shellSchemas.rm.input)
    .handler(({ context, input }) =>
      rm(context.fs, input.path, { recursive: input.recursive }),
    ),
  mv: procedure
    .input(shellSchemas.mv.input)
    .handler(({ context, input }) => mv(context.fs, input.from, input.to)),
  findmnt: procedure.handler(({ context }) => findmnt(context.fs)),
  mount: procedure
    .input(shellSchemas.mount.input)
    .handler(({ context, input }) =>
      mount(context.fs, input.path, input.config),
    ),
  umount: procedure
    .input(shellSchemas.umount.input)
    .handler(({ context, input }) => umount(context.fs, input.path)),
};

export default new Hono<{
  Variables: { cred: Cred; fs: VirtualFileSystem };
}>().all(
  "*",
  ((handler) => async (c) => {
    const { matched, response } = await handler.handle(c.req.raw, {
      prefix: "/__cf_fs/shell",
      context: { fs: c.get("fs"), cred: c.get("cred") },
    });
    return matched ? response : c.notFound();
  })(
    new RPCHandler(router, {
      interceptors: [onError((error) => console.error(error))],
    }),
  ),
);
