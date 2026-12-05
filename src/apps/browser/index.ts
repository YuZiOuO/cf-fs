import { Buffer } from "node:buffer";
import { basename, join } from "node:path/posix";
import { LazyFile } from "@remix-run/lazy-file";
import { createFileResponse } from "@remix-run/response/file";
import { Hono } from "hono";
import { html as escapedHtml } from "hono/html";
import { contentType } from "mime-types";
import { version } from "../../../package.json";
import uploadScript from "../../../.wrangler/upload";
import { createFileSystem, NotFoundError } from "../../fs";
import { decodePath, toHref } from "../../path";

const browser = new Hono<{ Bindings: CloudflareBindings }>();
const NAME_WIDTH = 50;

browser.get("/__cf_fs/upload.js", (c) =>
  c.body(uploadScript, 200, {
    "Content-Type": "text/javascript; charset=utf-8",
  }),
);

browser.get("*", async (c, next) => {
  const requestUrl = new URL(c.req.url);
  let path: string;
  try {
    path = decodePath(requestUrl.pathname);
  } catch {
    return c.text("Invalid path", 400);
  }

  const fs = createFileSystem(c.env);
  let stat;
  try {
    stat = await fs.userOperations.stat(path);
  } catch (err) {
    if (err instanceof NotFoundError) return next();
    throw err;
  }
  if (stat.kind === "file") {
    if (!requestUrl.searchParams.has("download")) return next();
    const file = new LazyFile(
      {
        byteLength: stat.size,
        stream(start = 0, end = stat.size) {
          const { readable, writable } = new FixedLengthStream(end - start);
          c.executionCtx.waitUntil(
            fs.userOperations
              .read(path, start, end - start)
              .then((body) => body.pipeTo(writable))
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
  }

  if (path !== "/" && !requestUrl.pathname.endsWith("/"))
    return c.redirect(`${toHref(path, true)}${requestUrl.search}`, 301);

  const entries = (
    await Promise.all(
      (await fs.userOperations.list(path))
        .filter((name) => !name.startsWith("."))
        .map(async (name) => {
          const stat = await fs.userOperations.stat(join(path, name));
          return {
            name,
            directory: stat.kind === "dir",
            size: stat.size,
            modifiedTime: stat.modifiedTime,
          };
        }),
    )
  ).sort(
    (a, b) =>
      Number(b.directory) - Number(a.directory) ||
      Buffer.compare(Buffer.from(a.name), Buffer.from(b.name)),
  );

  const title = path === "/" ? "/" : `${path}/`;
  return c.html(
    [
      escapedHtml`<html>\r\n`,
      escapedHtml`<head><title>Index of ${title}</title></head>\r\n`,
      escapedHtml`<body>\r\n`,
      escapedHtml`<h1>Index of ${title}</h1>`,
      escapedHtml`<form id="upload">
        <input type="file" name="files" aria-label="Files to upload" multiple required>
        <button>Upload</button>
        <output aria-live="polite"></output>
      </form>\r\n`,
      escapedHtml`<hr><pre><a href="../">../</a>\r\n`,
      ...entries.map((entry) => {
        const characters = Array.from(entry.name);
        const truncated = characters.length > NAME_WIDTH;
        const slash =
          entry.directory && characters.length < NAME_WIDTH ? "/" : "";
        const shown = truncated
          ? `${characters.slice(0, NAME_WIDTH - 3).join("")}..>`
          : `${entry.name}${slash}`;
        const href = `${encodeURIComponent(entry.name).replace(
          /[!'()*]/g,
          (character) =>
            `%${character.charCodeAt(0).toString(16).toUpperCase()}`,
        )}${entry.directory ? "/" : "?download"}`;
        const [day, month, year, clock] = new Date(entry.modifiedTime)
          .toUTCString()
          .slice(5)
          .split(" ");
        return escapedHtml`<a href="${href}">${shown}</a>${" ".repeat(
          truncated ? 0 : NAME_WIDTH - characters.length - slash.length,
        )} ${day}-${month}-${year} ${clock.slice(0, 5)} ${(entry.directory ? "-" : String(entry.size)).padStart(19)}\r\n`;
      }),
      escapedHtml`</pre><hr><footer>cf-fs v${version}</footer>\r\n`,
      escapedHtml`<script type="module" src="/__cf_fs/upload.js"></script>\r\n`,
      escapedHtml`</body>\r\n`,
      escapedHtml`</html>\r\n`,
    ].join(""),
  );
});

export default browser;
