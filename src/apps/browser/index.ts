import { Buffer } from "node:buffer";
import { join } from "node:path/posix";
import { Hono } from "hono";
import { etag } from "hono/etag";
import browserScript, { scriptPath } from "../../../.wrangler/browser";
import { createFileSystem, ENOENT } from "../../fs";
import * as vPath from "../../vPath";

const browser = new Hono<{ Bindings: CloudflareBindings }>();

browser.get(scriptPath, etag(), (c) =>
  c.body(browserScript, 200, {
    "Content-Type": "text/javascript; charset=utf-8",
  }),
);

browser.get("*", async (c, next) => {
  const requestUrl = new URL(c.req.url);
  let path;
  try {
    path = vPath.fromPathname(requestUrl.pathname);
  } catch {
    return c.text("Invalid path", 400);
  }

  const fs = createFileSystem(c.env);
  let stat;
  try {
    stat = await fs.userOperations.stat(path);
  } catch (err) {
    if (err instanceof ENOENT) return next();
    throw err;
  }
  if (stat.kind === "file") return next();

  if (path !== "/" && !requestUrl.pathname.endsWith("/"))
    return c.redirect(
      `${vPath.toPathname(path, true)}${requestUrl.search}`,
      301,
    );

  c.header("Vary", "Accept");
  const entries = (
    await Promise.all(
      (await fs.userOperations.readdir(path)).map(async (name) => {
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

  if (c.req.header("Accept") === "application/json") return c.json(entries);

  return c.html(`<html>\r
<head><title></title><link rel="modulepreload" href="${scriptPath}"><script type="module" src="${scriptPath}"></script><script id="entries" type="application/json">${JSON.stringify(entries).replace(/</g, "\\u003c")}</script></head>\r
<body></body>\r
</html>\r
`);
});

export default browser;
