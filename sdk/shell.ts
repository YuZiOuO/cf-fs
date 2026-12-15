import { createORPCClient } from "@orpc/client";
import { RPCLink } from "@orpc/client/fetch";
import { EventPublisher, eventIterator, type RouterClient } from "@orpc/server";
import Cloudflare from "cloudflare";
import { hc } from "hono/client";
import { createHash } from "node:crypto";
import { downloadFile } from "ipull";
import { Upload } from "tus-js-client";
import { z } from "zod";
import { router as shellRouter, shellSchemas } from "../src/apps/shell";
import type { UploadAppType } from "../src/apps/upload";
import * as vPath from "../src/vPath";
import { asset, procedure, type Context, type WranglerConfig } from "./context";

const chunkSize = 16 * 1024 * 1024;
const maxParallelUploads = 6;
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
  ls: procedure
    .errors({
      INSTANCE_NOT_READY: { status: 412 },
      ...shellRouter.ls["~orpc"].errorMap,
    })
    .input(shellSchemas.ls.extend(tagField))
    .output(z.array(shellSchemas.lsEntry))
    .handler(async ({ context, input }) =>
      (await shellCall(context, input.tag)).ls({ path: input.path }),
    ),
  mkdir: procedure
    .errors({
      INSTANCE_NOT_READY: { status: 412 },
      ...shellRouter.mkdir["~orpc"].errorMap,
    })
    .input(shellSchemas.mkdir.extend(tagField))
    .output(z.void())
    .handler(async ({ context, input }) => {
      await (
        await shellCall(context, input.tag)
      ).mkdir({
        path: input.path,
        recursive: input.recursive,
      });
    }),
  touch: procedure
    .errors({
      INSTANCE_NOT_READY: { status: 412 },
      ...shellRouter.touch["~orpc"].errorMap,
    })
    .input(shellSchemas.touch.extend(tagField))
    .output(z.void())
    .handler(async ({ context, input }) => {
      await (
        await shellCall(context, input.tag)
      ).touch({
        path: input.path,
      });
    }),
  cp: procedure
    .errors({
      INSTANCE_NOT_READY: { status: 412 },
      ...shellRouter.cp["~orpc"].errorMap,
    })
    .input(shellSchemas.cp.extend(tagField))
    .output(z.void())
    .handler(async ({ context, input }) => {
      await (
        await shellCall(context, input.tag)
      ).cp({
        from: input.from,
        to: input.to,
        recursive: input.recursive,
      });
    }),
  rm: procedure
    .errors({
      INSTANCE_NOT_READY: { status: 412 },
      ...shellRouter.rm["~orpc"].errorMap,
    })
    .input(shellSchemas.rm.extend(tagField))
    .output(z.void())
    .handler(async ({ context, input }) => {
      await (
        await shellCall(context, input.tag)
      ).rm({
        path: input.path,
        recursive: input.recursive,
      });
    }),
  mv: procedure
    .errors({
      INSTANCE_NOT_READY: { status: 412 },
      ...shellRouter.mv["~orpc"].errorMap,
    })
    .input(shellSchemas.mv.extend(tagField))
    .output(z.void())
    .handler(async ({ context, input }) => {
      await (
        await shellCall(context, input.tag)
      ).mv({
        from: input.from,
        to: input.to,
      });
    }),
  findmnt: procedure
    .errors({
      INSTANCE_NOT_READY: { status: 412 },
      ...shellRouter.findmnt["~orpc"].errorMap,
    })
    .input(z.object(tagField))
    .output(
      z.array(
        z.discriminatedUnion("type", [
          z.object({
            path: z.string(),
            type: z.literal("r2"),
            binding: z.string(),
            bucket: z.string(),
          }),
          shellSchemas.mount.shape.config.options[1]
            .omit({ accessKeyId: true, accessKeySecret: true })
            .extend({ path: z.string() }),
        ]),
      ),
    )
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
              bucket:
                r2Buckets.get(record.config.binding) ?? record.config.binding,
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
    .input(
      z.discriminatedUnion("type", [
        shellSchemas.umount.extend(tagField).extend({
          type: z.literal("r2"),
          name: z.string().optional(),
        }),
        shellSchemas.mount.shape.config.options[1].extend({
          tag: z.string().min(1),
          path: z.string().min(1),
        }),
      ]),
    )
    .output(
      z.discriminatedUnion("type", [
        z.object({
          path: z.string(),
          type: z.literal("r2"),
          binding: z.string(),
          bucket: z.string(),
        }),
        shellSchemas.mount.shape.config.options[1]
          .omit({ accessKeyId: true, accessKeySecret: true })
          .extend({ path: z.string() }),
      ]),
    )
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
          rules: [
            {
              id: "abort-incomplete-multipart",
              enabled: true,
              conditions: { prefix: "" },
              abortMultipartUploadsTransition: {
                condition: { type: "Age", maxAge: 24 * 60 * 60 },
              },
            },
          ],
        });

        if (
          !bindings.some((b) => b.type === "r2_bucket" && b.name === binding)
        ) {
          const { exports } = Bun.JSONC.parse(
            await asset("wrangler.jsonc").text(),
          ) as WranglerConfig;
          const form = new FormData();
          form.set(
            "settings",
            JSON.stringify({
              exports,
              bindings: [
                ...bindings.map(({ name }) => ({ name, type: "inherit" })),
                { name: binding, type: "r2_bucket", bucket_name: bucket },
              ],
            }),
          );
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
    .input(shellSchemas.umount.extend(tagField))
    .output(z.void())
    .handler(async ({ context, input }) => {
      await (
        await shellCall(context, input.tag, { refresh: true })
      ).umount({
        path: input.path,
      });
    }),
  upload: procedure
    .errors({
      BAD_REQUEST: { status: 400 },
      INSTANCE_NOT_READY: { status: 412 },
      UPSTREAM_FAILED: { status: 502 },
    })
    .input(
      z.object({
        tag: z.string().min(1),
        path: z.string().min(1),
        localPath: z.string().min(1),
      }),
    )
    .output(
      eventIterator(z.object({ transferred: z.number(), total: z.number() })),
    )
    .handler(async function* ({ context, input, signal, errors }) {
      signal?.throwIfAborted();
      const file = Bun.file(input.localPath);
      if (!(await file.exists()))
        throw errors.BAD_REQUEST({
          message: `Local file not found: ${input.localPath}`,
        });
      const { baseUrl, rootToken } = await context.instance(input.tag);
      const pathname = vPath.toPathname(vPath.fromPathname(input.path));
      const count = Math.min(
        maxParallelUploads,
        Math.max(2, Math.ceil(file.size / chunkSize)),
      );
      const ends = Array.from({ length: count }, (_, index) =>
        Math.min(
          file.size,
          Math.ceil(((index + 1) * file.size) / count / chunkSize) * chunkSize,
        ),
      );
      const uploads = hc<UploadAppType>(baseUrl, {
        headers: {
          Authorization: `Bearer ${rootToken}`,
          "Tus-Resumable": "1.0.0",
        },
        fetch: (req: RequestInfo | URL, init?: RequestInit) =>
          context.fetch(req, init, `Upload session "${input.path}"`),
      });
      const sessionRes = await uploads.session.$post({
        json: { path: pathname, ends },
      });
      const { parallelUploadUrls } = (await sessionRes.json()) as {
        parallelUploadUrls: string[];
      };
      const [sessionId] = new URL(parallelUploadUrls[0]).pathname
        .slice(1)
        .split("~");

      const pub = new EventPublisher<{
        p: { transferred: number; total: number };
      }>();
      const ac = new AbortController();
      const sub = pub.subscribe("p", {
        signal: signal ? AbortSignal.any([signal, ac.signal]) : ac.signal,
      });
      let ok = false;
      const { promise: done, resolve, reject } = Promise.withResolvers<void>();
      const upload = new Upload(file, {
        endpoint: new URL("/", baseUrl).href,
        headers: { Authorization: `Bearer ${rootToken}` },
        // Use Bun's native fetch instead of tus's NodeHttpStack (node:https) so progress only advances on server-confirmed offsets.
        httpStack: {
          getName: () => "BunFetchHttpStack",
          createRequest(method, url) {
            const headers: Record<string, string> = {};
            const ac = new AbortController();
            return {
              getMethod: () => method,
              getURL: () => url,
              setHeader: (k, v) => {
                headers[k] = v;
              },
              getHeader: (k) => headers[k],
              setProgressHandler: () => {},
              abort: async () => {
                ac.abort();
              },
              getUnderlyingObject: () => null,
              async send(body) {
                const res = await fetch(url, {
                  method,
                  headers,
                  body,
                  signal: ac.signal,
                });
                const text = await res.text();
                return {
                  getStatus: () => res.status,
                  getHeader: (k) => res.headers.get(k) ?? undefined,
                  getBody: () => text,
                  getUnderlyingObject: () => res,
                };
              },
            };
          },
        },
        // Slice Bun.file directly (zero-copy) since tus's Node fileReader rejects Blob/BunFile.
        fileReader: {
          openFile: async (input: Blob) => ({
            size: input.size,
            slice: async (start, end) => ({
              value: input.slice(start, end),
              done: end >= input.size,
            }),
            close() {},
          }),
        },
        chunkSize,
        parallelUploads: ends.length,
        parallelUploadBoundaries: ends.map((end, index) => ({
          start: ends[index - 1] ?? 0,
          end,
        })),
        onProgress: (transferred, total) =>
          pub.publish("p", { transferred, total }),
        onError: (error) =>
          reject(
            errors.UPSTREAM_FAILED({
              message: `Upload "${input.path}" failed: ${error.message}`,
              cause: error,
            }),
          ),
        onSuccess: () => {
          ok = true;
          pub.publish("p", { transferred: file.size, total: file.size });
          resolve();
        },
      });
      upload.resumeFromPreviousUpload({
        size: file.size,
        metadata: { path: pathname },
        creationTime: new Date().toISOString(),
        uploadUrl: null,
        urlStorageKey: "",
        parallelUploadUrls,
      });
      const task = done.finally(() => ac.abort());
      upload.start();

      try {
        yield { transferred: 0, total: file.size };
        yield* sub;
      } catch (err) {
        if (!ac.signal.aborted) throw err;
      } finally {
        if (!ok) {
          await upload.abort().catch(() => {});
          await uploads.session[":id"]
            .$delete({ param: { id: sessionId } })
            .catch(() => {});
        }
      }
      await task;
    }),
  download: procedure
    .errors({
      INSTANCE_NOT_READY: { status: 412 },
      UPSTREAM_FAILED: { status: 502 },
    })
    .input(
      z.object({
        tag: z.string().min(1),
        path: z.string().min(1),
        localPath: z.string().min(1),
      }),
    )
    .output(
      eventIterator(z.object({ transferred: z.number(), total: z.number() })),
    )
    .handler(async function* ({ context, input, signal }) {
      signal?.throwIfAborted();
      const { baseUrl, rootToken } = await context.instance(input.tag);
      const d = await downloadFile({
        url: `${baseUrl}${vPath.toPathname(vPath.fromPathname(input.path))}?download`,
        savePath: input.localPath,
        headers: { Authorization: `Bearer ${rootToken}` },
        cliProgress: false,
      });
      const pub = new EventPublisher<{
        p: { transferred: number; total: number };
      }>();
      const ac = new AbortController();
      const sub = pub.subscribe("p", {
        signal: signal ? AbortSignal.any([signal, ac.signal]) : ac.signal,
      });
      d.on("progress", ({ transferredBytes, totalBytes }) =>
        pub.publish("p", { transferred: transferredBytes, total: totalBytes }),
      );
      const task = d.download().finally(() => ac.abort());
      try {
        yield* sub;
      } catch (err) {
        if (!ac.signal.aborted) throw err;
      } finally {
        if (!ac.signal.aborted) await d.close(false).catch(() => {});
      }
      await task;
    }),
};
