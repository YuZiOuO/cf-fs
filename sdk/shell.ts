import { createORPCClient } from "@orpc/client";
import { RPCLink } from "@orpc/client/fetch";
import type { RouterClient } from "@orpc/server";
import Cloudflare from "cloudflare";
import { createHash } from "node:crypto";
import { z } from "zod";
import { router as shellRouter, shellSchemas } from "../src/apps/shell";
import {
  asset,
  procedure,
  type Context,
  type WranglerConfig,
} from "./context";

const tagField = { tag: z.string().min(1) };

async function shellCall(
  ctx: Context,
  instanceTag: string,
  options?: { cf?: Awaited<ReturnType<Context["cf"]>>; refresh?: boolean },
) {
  const { baseUrl, rootToken } = await ctx.instance(instanceTag, options);
  return createORPCClient<RouterClient<typeof shellRouter>>(
    new RPCLink({
      url: `${baseUrl}/__cf_fs/shell`,
      headers: () => ({ Authorization: `Bearer ${rootToken}` }),
    }),
  );
}

export const shell = {
  findmnt: procedure
    .errors({
      INSTANCE_NOT_READY: { status: 412 },
      ...shellRouter.findmnt["~orpc"].errorMap,
    })
    .input(z.object(tagField)).output(z.array(z.discriminatedUnion("type", [
    z.object({
      path: z.string(),
      type: z.literal("r2"),
      binding: z.string(),
      bucket: z.string(),
    }),
    shellSchemas.mount.shape.config.options[1]
      .omit({ accessKeyId: true, accessKeySecret: true })
      .extend({ path: z.string() }),
  ])))
    .handler(async ({ context, input }) => {
      const { bindings } = await context.instance(input.tag, { refresh: true });
      const records = await (await shellCall(context, input.tag)).findmnt();
      const r2Buckets = new Map(
        bindings.flatMap((binding) =>
          binding.type === "r2_bucket"
            ? [[binding.name, binding.bucket_name] as const]
            : [],
        ),
      );
      return records.map((record) =>
        record.config.type === "r2"
          ? {
              path: record.path,
              type: "r2" as const,
              binding: record.config.binding,
              bucket: r2Buckets.get(record.config.binding) ?? record.config.binding,
            }
          : {
              path: record.path,
              type: "s3" as const,
              endpoint: record.config.endpoint,
              bucket: record.config.bucket,
              ...(record.config.region ? { region: record.config.region } : {}),
            },
      );
    }),
  mount: procedure
    .errors({
      INSTANCE_NOT_READY: { status: 412 },
      INVALID_BUCKET_NAME: { status: 400 },
      ...shellRouter.mount["~orpc"].errorMap,
    })
    .input(z.discriminatedUnion("type", [
    shellSchemas.umount.extend(tagField).extend({
      type: z.literal("r2"),
      name: z.string().optional(),
    }),
    shellSchemas.mount.shape.config.options[1].extend({
      tag: z.string().min(1),
      path: z.string().min(1),
    }),
  ])).output(z.discriminatedUnion("type", [
    z.object({
      path: z.string(),
      type: z.literal("r2"),
      binding: z.string(),
      bucket: z.string(),
    }),
    shellSchemas.mount.shape.config.options[1]
      .omit({ accessKeyId: true, accessKeySecret: true })
      .extend({ path: z.string() }),
  ]))
    .handler(async ({ context, input, errors }) => {
      const { cloudflare, account } = await context.cf();
      const { bindings, worker } = await context.instance(input.tag, {
        cf: { cloudflare, account },
        refresh: true,
      });
      const api = await shellCall(context, input.tag);

      if (input.type === "r2") {
        const name = input.name ?? "default";
        const bucket = `${worker}-${name}`;
        if (!/^[a-z0-9][a-z0-9-]*$/.test(name) || bucket.length > 63)
          throw errors.INVALID_BUCKET_NAME({
            message: `Invalid R2 bucket name suffix "${name}" (use lowercase letters, digits, hyphens; max ${63 - worker.length - 1} chars).`,
          });
        const binding = `R2_${createHash("sha256").update(bucket).digest("hex").slice(0, 16)}`;

        try {
          await cloudflare.r2.buckets.get(bucket, account);
        } catch (error) {
          if (!(error instanceof Cloudflare.NotFoundError)) throw error;
          await cloudflare.r2.buckets.create({ ...account, name: bucket });
        }
        await cloudflare.r2.buckets.lifecycle.update(bucket, {
          ...account,
          rules: [{
            id: "abort-incomplete-multipart",
            enabled: true,
            conditions: { prefix: "" },
            abortMultipartUploadsTransition: {
              condition: { type: "Age", maxAge: 24 * 60 * 60 },
            },
          }],
        });

        if (!bindings.some((b) => b.type === "r2_bucket" && b.name === binding)) {
          const { exports } = Bun.JSONC.parse(
            await asset("wrangler.jsonc").text(),
          ) as WranglerConfig;
          const form = new FormData();
          form.set("settings", JSON.stringify({
            exports,
            bindings: [
              ...bindings.map(({ name }) => ({ name, type: "inherit" })),
              { name: binding, type: "r2_bucket", bucket_name: bucket },
            ],
          }));
          await cloudflare.patch(
            `/accounts/${account.account_id}/workers/scripts/${worker}/settings`,
            { body: form },
          );
          context.invalidate(input.tag);
        }

        await api.mount({
          path: input.path,
          config: { type: "r2", binding },
        });
        return { path: input.path, type: "r2" as const, binding, bucket };
      }

      await api.mount({
        path: input.path,
        config: {
          type: "s3",
          endpoint: input.endpoint,
          bucket: input.bucket,
          accessKeyId: input.accessKeyId,
          accessKeySecret: input.accessKeySecret,
          ...(input.region ? { region: input.region } : {}),
        },
      });
      return {
        path: input.path,
        type: "s3" as const,
        endpoint: input.endpoint,
        bucket: input.bucket,
        ...(input.region ? { region: input.region } : {}),
      };
    }),
  umount: procedure
    .errors({
      INSTANCE_NOT_READY: { status: 412 },
      ...shellRouter.umount["~orpc"].errorMap,
    })
    .input(shellSchemas.umount.extend(tagField)).output(z.void())
    .handler(async ({ context, input }) => {
      await (await shellCall(context, input.tag, { refresh: true })).umount({
        path: input.path,
      });
    }),
};
