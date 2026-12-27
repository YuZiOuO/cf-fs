import { onError, os } from "@orpc/server";
import { RPCHandler } from "@orpc/server/fetch";
import { Hono } from "hono";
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
import { bashErrors, bashSchemas } from "./schema";

export { bashErrors, bashSchemas } from "./schema";

const procedure = os
  .$context<{ fs: VirtualFileSystem; cred: Cred }>()
  .errors(bashErrors)
  .use(async ({ next, errors }) => {
    try {
      return await next();
    } catch (err) {
      if (err instanceof FsError) {
        const make = errors[err.name as keyof typeof errors];
        if (make) throw make({ message: err.message });
      }
      if (err instanceof ShellError)
        throw errors.BASH_ERROR({ message: err.message });
      throw err;
    }
  });

export const router = {
  ls: procedure
    .input(bashSchemas.ls.input)
    .handler(async ({ context, input }) =>
      (await ls(context.fs, input.path)).map((entry) => ({
        ...entry,
        permission: convert.number(entry.permission),
      })),
    ),
  mkdir: procedure
    .input(bashSchemas.mkdir.input)
    .handler(({ context, input }) =>
      mkdir(context.fs, input.path, { recursive: input.recursive }),
    ),
  touch: procedure
    .input(bashSchemas.touch.input)
    .handler(({ context, input }) => touch(context.fs, input.path)),
  cp: procedure
    .input(bashSchemas.cp.input)
    .handler(({ context, input }) =>
      cp(context.fs, input.from, input.to, { recursive: input.recursive }),
    ),
  rm: procedure
    .input(bashSchemas.rm.input)
    .handler(({ context, input }) =>
      rm(context.fs, input.path, { recursive: input.recursive }),
    ),
  mv: procedure
    .input(bashSchemas.mv.input)
    .handler(({ context, input }) => mv(context.fs, input.from, input.to)),
  findmnt: procedure.handler(({ context }) => findmnt(context.fs)),
  mount: procedure
    .input(bashSchemas.mount.input)
    .handler(({ context, input }) =>
      mount(context.fs, input.path, input.config),
    ),
  umount: procedure
    .input(bashSchemas.umount.input)
    .handler(({ context, input }) => umount(context.fs, input.path)),
};

export default new Hono<{
  Variables: { cred: Cred; fs: VirtualFileSystem };
}>().all(
  "*",
  ((handler) => async (c) => {
    const { matched, response } = await handler.handle(c.req.raw, {
      prefix: "/__cf_fs/bash",
      context: { fs: c.get("fs"), cred: c.get("cred") },
    });
    return matched ? response : c.notFound();
  })(
    new RPCHandler(router, {
      interceptors: [onError((error) => console.error(error))],
    }),
  ),
);
