import { z } from "zod";

export const bashErrors = {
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
  BASH_ERROR: { status: 400 },
} as const;

export const bashSchemas = {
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
      azure: z.object({
        type: z.literal("azure"),
        connectionString: z.string().min(1),
        container: z.string().min(1),
      }),
    },
  ) => ({
    input: z.object({
      path: z.string().min(1),
      config: z.discriminatedUnion("type", [
        config.r2,
        config.s3,
        config.azure,
      ]),
    }),
    config,
  }))(),
  umount: {
    input: z.object({ path: z.string().min(1) }),
  },
};
