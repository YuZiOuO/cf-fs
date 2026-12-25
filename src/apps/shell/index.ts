import { os } from "@orpc/server";
import { RPCHandler } from "@orpc/server/fetch";
import { Hono } from "hono";
import { sign } from "hono/jwt";
import { convert } from "unix-permissions";
import { z } from "zod";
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

export const shellSchemas = {
  su: {
    input: z.object({
      uid: z.int().min(0).max(0xfffffffe).default(0),
      gid: z.int().min(0).max(0xfffffffe).default(0),
      groups: z.array(z.int().min(0).max(0xfffffffe)).default([]),
      ttl: z
        .int()
        .min(1)
        .max(30 * 24 * 3600)
        .default(900),
    }),
    output: z.object({
      token: z.string(),
      exp: z.number(),
    }),
  },
  chown: {
    input: z.object({
      path: z.string().min(1),
      uid: z.int().min(-1).max(0xfffffffe),
      gid: z.int().min(-1).max(0xfffffffe),
    }),
  },
  chmod: {
    input: z.object({
      path: z.string().min(1),
      mode: z.int().min(0).max(0o777),
    }),
  },
  ls: {
    input: z.object({ path: z.string().min(1) }),
    output: z.array(
      z.object({
        name: z.string(),
        kind: z.enum(["file", "dir"]),
        size: z.number(),
        uid: z.number(),
        gid: z.number(),
        permission: z.number(),
        modifiedTime: z.number(),
      }),
    ),
  },
  mkdir: {
    input: z.object({
      path: z.string().min(1),
      recursive: z.boolean().optional(),
    }),
  },
  touch: {
    input: z.object({ path: z.string().min(1) }),
  },
  cp: {
    input: z.object({
      from: z.string().min(1),
      to: z.string().min(1),
      recursive: z.boolean().optional(),
    }),
  },
  rm: {
    input: z.object({
      path: z.string().min(1),
      recursive: z.boolean().optional(),
    }),
  },
  mv: {
    input: z.object({ from: z.string().min(1), to: z.string().min(1) }),
  },
  mount: ((
    config = {
      r2: z.object({
        type: z.literal("r2"),
        binding: z.string().min(1),
      }),
      s3: z.object({
        type: z.literal("s3"),
        endpoint: z.url(),
        bucket: z.string().min(1),
        accessKeyId: z.string().min(1),
        accessKeySecret: z.string().min(1),
        region: z.string().min(1).optional(),
      }),
    },
  ) => ({
    input: z.object({
      path: z.string().min(1),
      config: z.discriminatedUnion("type", [config.r2, config.s3]),
    }),
    config,
  }))(),
  umount: {
    input: z.object({ path: z.string().min(1) }),
  },
};

const procedure = os
  .$context<{ fs: VirtualFileSystem; env: CloudflareBindings; cred: Cred }>()
  .errors({
    EACCES: { status: 403 },
    ENOENT: { status: 404 },
    EEXIST: { status: 409 },
    ENOTDIR: { status: 400 },
    EISDIR: { status: 400 },
    ENOTEMPTY: { status: 400 },
    EXDEV: { status: 400 },
    EBUSY: { status: 400 },
    EINVAL: { status: 400 },
    EIO: { status: 500 },
    SHELL_ERROR: { status: 400 },
  })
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
        context.env.SIGNING_KEY,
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
  Bindings: CloudflareBindings;
  Variables: { cred: Cred; fs: VirtualFileSystem };
}>().all(
  "*",
  ((handler) => async (c) => {
    const { matched, response } = await handler.handle(c.req.raw, {
      prefix: "/__cf_fs/shell",
      context: { fs: c.get("fs"), env: c.env, cred: c.get("cred") },
    });
    return matched ? response : c.notFound();
  })(new RPCHandler(router)),
);
