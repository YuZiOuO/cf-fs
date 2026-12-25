import { zValidator } from "@hono/zod-validator";
import { DataStore, ERRORS, Server, Upload } from "@tus/server";
import { Hono } from "hono";
import { constants } from "node:fs";
import { dirname, join } from "node:path/posix";
import { z } from "zod";
import { EACCES, ENOENT } from "../../fs/errors";
import type { VirtualFileSystem } from "../../fs/interface";
import * as shell from "../../shell";
import * as vPath from "../../vPath";

const sessionKey = "cf-fs-tus";

class UploadStore extends DataStore {
  constructor(readonly fs: VirtualFileSystem) {
    super();
  }

  paths(id: string) {
    const [encoded, nonce] = id.split(/[.~]/);
    const target = Buffer.from(encoded, "base64url").toString();
    return {
      temporary: join(dirname(target), `.cf-fs-upload-${nonce}`),
      target,
    };
  }

  override async getUpload(id: string) {
    const { temporary, target } = this.paths(id);
    for (const path of [temporary, target]) {
      try {
        const attributes = await this.fs.userOperations.listXAttrs(path);
        if (attributes[sessionKey]) {
          const upload = (
            JSON.parse(attributes[sessionKey]) as Partial<
              Record<string, Pick<Upload, "size" | "metadata">>
            >
          )[id];
          if (upload)
            return new Upload({
              ...upload,
              id,
              offset: Number(attributes[`${sessionKey}:${id}`] ?? 0),
              storage: { type: "cf-fs", path },
            });
        }
      } catch (error) {
        if (!(error instanceof ENOENT)) throw error;
      }
    }
    throw Object.assign(
      new Error(ERRORS.FILE_NOT_FOUND.body),
      ERRORS.FILE_NOT_FOUND,
    );
  }
}

const app = new Hono<{ Bindings: { fs: VirtualFileSystem } }>()
  .onError((error, c) => {
    if (error instanceof EACCES) return c.text("Forbidden", 403);
    if (error instanceof ENOENT) return c.body(null, 404);
    throw error;
  })
  .post(
    "/session",
    zValidator(
      "json",
      z.object({
        path: z.string(),
        ends: z.array(z.number()),
      }),
    ),
    async (c) => {
      const { path, ends } = c.req.valid("json");
      const store = new UploadStore(c.env.fs);
      const id = `${Buffer.from(vPath.fromPathname(path)).toString("base64url")}.${crypto.randomUUID()}`;
      const starts = [0, ...ends];
      const partials = ends.map((end, index) => {
        const start = starts[index];
        return {
          id: `${id}~${index}`,
          size: end - start,
          metadata: { start: String(start) },
        };
      });
      const { temporary } = store.paths(id);
      await shell.touch(store.fs, temporary);
      await store.fs.userOperations.setXAttr(
        temporary,
        sessionKey,
        JSON.stringify(
          Object.fromEntries(
            [
              { id, size: ends.at(-1)!, metadata: { start: "0" } },
              ...partials,
            ].map(({ id, ...upload }) => [id, upload]),
          ),
        ),
      );
      return c.json({
        parallelUploadUrls: partials.map(
          ({ id }) => new URL(`/${id}`, c.req.url).href,
        ),
      });
    },
  )
  .delete("/session/:id", async (c) => {
    const store = new UploadStore(c.env.fs);
    await store.fs.userOperations.remove(
      store.paths(c.req.param("id")).temporary,
    );
    return c.body(null, 204);
  })
  .post("/", async (c) => {
    const store = new UploadStore(c.env.fs);
    const [partialUrl] = c.req.header("Upload-Concat")!.slice(6).split(" ");
    const [id] = new URL(partialUrl).pathname.slice(1).split("~");
    const upload = await store.getUpload(id);
    const { target } = store.paths(upload.id);
    await store.fs.userOperations.pread(upload.storage!.path, 0, 0);
    await store.fs.userOperations.rename(upload.storage!.path, target);
    await store.fs.userOperations.setXAttr(
      target,
      `${sessionKey}:${id}`,
      String(upload.size),
    );
    return new Response(null, {
      status: 201,
      headers: { "Tus-Resumable": "1.0.0", Location: `/${upload.id}` },
    });
  })
  // Hono matches HEAD requests against GET routes.
  .on(["GET", "PATCH"], "/:id", async (c) => {
    const store = new UploadStore(c.env.fs);
    const server = new Server({
      path: "/",
      datastore: store,
      onResponseError: (_, error) =>
        error instanceof EACCES
          ? { status_code: 403, body: "Forbidden" }
          : undefined,
    });
    // Keep tus protocol handling while bypassing its Node stream adapter.
    Object.assign(server.handlers.PATCH, {
      async writeToStore(
        body: ReadableStream<Uint8Array> | null,
        upload: Upload,
      ) {
        const length = Number(c.req.header("Content-Length"));
        await store.fs.userOperations.pwrite(
          upload.storage!.path,
          body!,
          length,
          {
            offset: Number(upload.metadata!.start) + upload.offset,
            flags: constants.O_DIRECT,
          },
        );
        upload.offset += length;
        await store.fs.userOperations.setXAttr(
          upload.storage!.path,
          `${sessionKey}:${upload.id}`,
          String(upload.offset),
        );
        return upload.offset;
      },
    });
    return server.handleWeb(c.req.raw);
  });

export type UploadAppType = typeof app;
export default new Hono<{ Variables: { fs: VirtualFileSystem } }>().all(
  "*",
  (c, next) =>
    c.req.header("Tus-Resumable")
      ? app.fetch(c.req.raw, { fs: c.get("fs") }, c.executionCtx)
      : next(),
);
