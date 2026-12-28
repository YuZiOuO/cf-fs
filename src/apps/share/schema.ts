import { z } from "zod";

export const shareErrors = {
  EACCES: { status: 403 },
  ENOENT: { status: 404 },
  EIO: { status: 500 },
} as const;

export const shareSchemas = {
  create: {
    input: z.object({
      paths: z.array(z.string().min(1)).min(1),
      ttl: z
        .int()
        .min(1)
        .max(30 * 24 * 3600)
        .default(3600),
      unlisted: z.boolean().default(false),
    }),
    output: z.object({
      token: z.string(),
      exp: z.number(),
    }),
  },
  list: {
    output: z.array(
      z.object({
        paths: z.array(z.string()),
        exp: z.number(),
      }),
    ),
  },
};
