import { createORPCClient } from "@orpc/client";
import { RPCLink } from "@orpc/client/fetch";
import {
  EventPublisher,
  eventIterator,
  onError,
  ORPCError,
  type RouterClient,
} from "@orpc/server";
import Cloudflare from "cloudflare";
import { hc } from "hono/client";
import { createHash } from "node:crypto";
import { downloadFile } from "ipull";
import { Upload } from "tus-js-client";
import { z } from "zod";
import type { router as shareRouter } from "../src/apps/share";
import { shareErrors, shareSchemas } from "../src/apps/share/schema";
import type { router as bashRouter } from "../src/apps/bash";
import { bashErrors, bashSchemas } from "../src/apps/bash/schema";
import type { UploadAppType } from "../src/apps/upload";
import * as vPath from "../src/vPath";
import { procedure, workerConfig, type Context } from "./context";

const chunkSize = 16 * 1024 * 1024;
const maxParallelUploads = 6;
const bashProcedure = procedure.errors({
  UPSTREAM_FAILED: { status: 502 },
  ...bashErrors,
});

const shareProcedure = procedure.errors({
  UPSTREAM_FAILED: { status: 502 },
  ...shareErrors,
});

async function bashCall(ctx: Context, instanceTag: string) {
  const [{ baseUrl }, { token }] = await Promise.all([
    ctx.getInstance(instanceTag),
    ctx.options.auth(),
  ]);
  return createORPCClient<RouterClient<typeof bashRouter>>(
    new RPCLink({
      url: `${baseUrl}/__cf_fs/bash`,
      headers: () => ({ Authorization: `Bearer ${token}` }),
      interceptors: [
        onError((cause) => {
          if (cause instanceof ORPCError && cause.code in bashErrors) return;
          throw new ORPCError("UPSTREAM_FAILED", {
            status: 502,
            defined: true,
            message: Error.isError(cause) ? cause.message : String(cause),
            cause,
          });
        }),
      ],
    }),
  );
}

async function shareCall(ctx: Context, instanceTag: string) {
  const [{ baseUrl }, { token }] = await Promise.all([
    ctx.getInstance(instanceTag),
    ctx.options.auth(),
  ]);
  return createORPCClient<RouterClient<typeof shareRouter>>(
    new RPCLink({
      url: `${baseUrl}/__cf_fs/share`,
      headers: () => ({ Authorization: `Bearer ${token}` }),
      interceptors: [
        onError((cause) => {
          if (cause instanceof ORPCError && cause.code in shareErrors) return;
          throw new ORPCError("UPSTREAM_FAILED", {
            status: 502,
            defined: true,
            message: Error.isError(cause) ? cause.message : String(cause),
            cause,
          });
        }),
      ],
    }),
  );
}

export const shell = {
  ls: bashProcedure
    .input(bashSchemas.ls.input.extend({ tag: z.string().min(1) }))
    .output(bashSchemas.ls.output)
    .handler(async ({ context, input: { tag, ...args } }) =>
      (await bashCall(context, tag)).ls(args),
    ),
  mkdir: bashProcedure
    .input(bashSchemas.mkdir.input.extend({ tag: z.string().min(1) }))
    .output(z.void())
    .handler(async ({ context, input: { tag, ...args } }) => {
      await (await bashCall(context, tag)).mkdir(args);
    }),
  touch: bashProcedure
    .input(bashSchemas.touch.input.extend({ tag: z.string().min(1) }))
    .output(z.void())
    .handler(async ({ context, input: { tag, ...args } }) => {
      await (await bashCall(context, tag)).touch(args);
    }),
  cp: bashProcedure
    .input(bashSchemas.cp.input.extend({ tag: z.string().min(1) }))
    .output(z.void())
    .handler(async ({ context, input: { tag, ...args } }) => {
      await (await bashCall(context, tag)).cp(args);
    }),
  rm: bashProcedure
    .input(bashSchemas.rm.input.extend({ tag: z.string().min(1) }))
    .output(z.void())
    .handler(async ({ context, input: { tag, ...args } }) => {
      await (await bashCall(context, tag)).rm(args);
    }),
  mv: bashProcedure
    .input(bashSchemas.mv.input.extend({ tag: z.string().min(1) }))
    .output(z.void())
    .handler(async ({ context, input: { tag, ...args } }) => {
      await (await bashCall(context, tag)).mv(args);
    }),
  findmnt: bashProcedure
    .input(z.object({ tag: z.string().min(1) }))
    .output(
      z.array(
        z.discriminatedUnion("type", [
          z.object({
            path: z.string(),
            type: z.literal("r2"),
            binding: z.string(),
            bucket: z.string(),
          }),
          bashSchemas.mount.config.s3
            .omit({ accessKeyId: true, accessKeySecret: true })
            .extend({ path: z.string() }),
          bashSchemas.mount.config.azure
            .omit({ connectionString: true })
            .extend({ path: z.string() }),
        ]),
      ),
    )
    .handler(async ({ context, input }) => {
      const [{ cloudflare, account }, { worker }] = await Promise.all([
        context.cf(),
        context.getInstance(input.tag),
      ]);
      const [{ bindings = [] }, records] = await Promise.all([
        cloudflare.workers.scripts.scriptAndVersionSettings.get(
          worker,
          account,
        ),
        (await bashCall(context, input.tag)).findmnt(),
      ]);
      const r2Buckets = new Map(
        bindings.flatMap((binding) =>
          binding.type === "r2_bucket"
            ? [[binding.name, binding.bucket_name] as const]
            : [],
        ),
      );
      return records.map((record) => {
        switch (record.config.type) {
          case "r2":
            return {
              path: record.path,
              type: "r2" as const,
              binding: record.config.binding,
              bucket:
                r2Buckets.get(record.config.binding) ?? record.config.binding,
            };
          case "s3":
            return {
              path: record.path,
              type: "s3" as const,
              endpoint: record.config.endpoint,
              bucket: record.config.bucket,
              ...(record.config.region ? { region: record.config.region } : {}),
            };
          case "azure":
            return {
              path: record.path,
              type: "azure" as const,
              container: record.config.container,
            };
        }
      });
    }),
  mount: bashProcedure
    .errors({
      INVALID_BUCKET_NAME: { status: 400 },
    })
    .input(
      z.discriminatedUnion("type", [
        z.object({
          tag: z.string().min(1),
          path: z.string().min(1),
          type: z.literal("r2"),
          name: z.string().min(1).optional(),
        }),
        bashSchemas.mount.config.s3.extend({
          tag: z.string().min(1),
          path: z.string().min(1),
        }),
        bashSchemas.mount.config.azure.extend({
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
        bashSchemas.mount.config.s3
          .omit({ accessKeyId: true, accessKeySecret: true })
          .extend({ path: z.string() }),
        bashSchemas.mount.config.azure
          .omit({ connectionString: true })
          .extend({ path: z.string() }),
      ]),
    )
    .handler(async ({ context, input, errors }) => {
      const { cloudflare, account } = await context.cf();
      const { worker } = await context.getInstance(input.tag);
      const api = await bashCall(context, input.tag);

      switch (input.type) {
        case "r2": {
          const { bindings = [] } =
            await cloudflare.workers.scripts.scriptAndVersionSettings.get(
              worker,
              account,
            );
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
            const form = new FormData();
            form.set(
              "settings",
              JSON.stringify({
                exports: workerConfig.exports,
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
          }

          await api.mount({
            path: input.path,
            config: { type: "r2", binding },
          });
          return { path: input.path, type: "r2" as const, binding, bucket };
        }
        case "s3": {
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
        }
        case "azure": {
          await api.mount({
            path: input.path,
            config: {
              type: "azure",
              connectionString: input.connectionString,
              container: input.container,
            },
          });
          return {
            path: input.path,
            type: "azure" as const,
            container: input.container,
          };
        }
      }
    }),
  umount: bashProcedure
    .input(bashSchemas.umount.input.extend({ tag: z.string().min(1) }))
    .output(z.void())
    .handler(async ({ context, input: { tag, ...args } }) => {
      await (await bashCall(context, tag)).umount(args);
    }),
  upload: bashProcedure
    .errors({ BAD_REQUEST: { status: 400 } })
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
      const [{ baseUrl }, { token }] = await Promise.all([
        context.getInstance(input.tag),
        context.options.auth(),
      ]);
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
          Authorization: `Bearer ${token}`,
          "Tus-Resumable": "1.0.0",
        },
      });
      const res = await uploads.session
        .$post({ json: { path: pathname, ends } })
        .catch((cause) => {
          throw errors.UPSTREAM_FAILED({
            message: Error.isError(cause) ? cause.message : String(cause),
            cause,
          });
        });
      if (!res.ok)
        throw errors.UPSTREAM_FAILED({
          message: `HTTP ${res.status}: ${(await res.text()) || res.statusText}`,
        });
      const { parallelUploadUrls } = await res.json();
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
        headers: { Authorization: `Bearer ${token}` },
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
              abort: () => Promise.try(() => ac.abort()),
              getUnderlyingObject: () => null,
              async send(body?: BodyInit | null) {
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
          openFile: (input: Blob) =>
            Promise.resolve({
              size: input.size,
              slice: (start, end) =>
                Promise.resolve({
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
  download: bashProcedure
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
      const [{ baseUrl }, { token }] = await Promise.all([
        context.getInstance(input.tag),
        context.options.auth(),
      ]);
      const fail = (cause: unknown): never => {
        throw errors.UPSTREAM_FAILED({
          message: `Download "${input.path}" failed: ${Error.isError(cause) ? cause.message : String(cause)}`,
          cause,
        });
      };
      const d = await downloadFile({
        url: `${baseUrl}${vPath.toPathname(vPath.fromPathname(input.path))}?download`,
        savePath: input.localPath,
        headers: { Authorization: `Bearer ${token}` },
        cliProgress: false,
      }).catch(fail);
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
      const task = d
        .download()
        .catch(fail)
        .finally(() => ac.abort());
      try {
        yield* sub;
      } catch (err) {
        if (!ac.signal.aborted) throw err;
      } finally {
        if (!ac.signal.aborted) await d.close().catch(() => {});
      }
      await task;
    }),
  share: {
    create: shareProcedure
      .input(shareSchemas.create.input.extend({ tag: z.string().min(1) }))
      .output(shareSchemas.create.output)
      .handler(async ({ context, input: { tag, ...args } }) =>
        (await shareCall(context, tag)).create(args),
      ),
    list: shareProcedure
      .input(z.object({ tag: z.string().min(1) }))
      .output(shareSchemas.list.output)
      .handler(async ({ context, input }) =>
        (await shareCall(context, input.tag)).list(),
      ),
  },
};
