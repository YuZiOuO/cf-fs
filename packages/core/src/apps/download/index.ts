import { basename } from "node:path/posix";
import { LazyFile } from "@remix-run/lazy-file";
import { createFileResponse } from "@remix-run/response/file";
import { Hono } from "hono";
import { contentType } from "mime-types";
import { EACCES, ENOENT } from "../../fs/errors";
import type { VirtualFileSystem } from "../../fs/interface";
import * as vPath from "../../vPath";

const download = new Hono<{ Variables: { fs: VirtualFileSystem } }>().onError(
  (err, c) => {
    if (err instanceof EACCES) return c.text("Forbidden", 403);
    if (err instanceof ENOENT) return c.text(err.message, 404);
    throw err;
  },
);

download.get("*", async (c, next) => {
  const requestUrl = new URL(c.req.url);
  if (!requestUrl.searchParams.has("download")) return next();

  let path;
  try {
    path = vPath.fromPathname(requestUrl.pathname);
  } catch {
    return c.text("Invalid path", 400);
  }

  const fs = c.get("fs");
  const stat = await fs.userOperations.stat(path);
  if (stat.kind !== "file") return c.text("Is a directory", 400);
  await fs.userOperations.pread(path, 0, 0);
  const file = new LazyFile(
    {
      byteLength: stat.size,
      stream(start = 0, end = stat.size) {
        const { readable, writable } = new FixedLengthStream(end - start);
        c.executionCtx.waitUntil(
          fs.userOperations
            .pread(path, start, end - start)
            .then((body) => body?.pipeTo(writable) ?? writable.close())
            .catch((error) => writable.abort(error).catch(() => {})),
        );
        return readable as ReadableStream<Uint8Array<ArrayBuffer>>;
      },
    },
    basename(path),
    {
      type: contentType(basename(path)) || "application/octet-stream",
      lastModified: stat.modifiedTime,
    },
  );
  return createFileResponse(file, c.req.raw, {
    acceptRanges: true,
    etag: "strong",
    digest: () => Promise.resolve(`${stat.size}-${stat.modifiedTime}`),
  });
});

export default download;
