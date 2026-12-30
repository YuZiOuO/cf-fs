import { Hono } from "hono";
import { etag } from "hono/etag";
import browserScript, { scriptPath } from "virtual:browser";
import { EACCES, ENOENT } from "../../fs/errors";
import type { Cred, VirtualFileSystem } from "../../fs/interface";
import { canAccess } from "../../fs/util";
import { ls } from "../../shell";
import * as vPath from "../../vPath";

const browser = new Hono<{
  Variables: { cred: Cred; fs: VirtualFileSystem };
}>().onError((err, c) => {
  if (err instanceof EACCES) return c.text("Forbidden", 403);
  throw err;
});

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

  const fs = c.get("fs");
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

  const cred = c.get("cred");

  c.header("Vary", "Accept");
  const entries = (await ls(fs, path))
    .filter((entry) => canAccess(cred, entry, "read"))
    .map(({ name, kind, size, modifiedTime }) => ({
      name,
      directory: kind === "dir",
      size,
      modifiedTime,
    }));

  if (c.req.header("Accept") === "application/json") return c.json(entries);

  return c.html(`<html>\r
<head><title></title><link rel="modulepreload" href="${scriptPath}"><script type="module" src="${scriptPath}"></script><script id="entries" type="application/json">${JSON.stringify(entries).replace(/</g, "\\u003c")}</script></head>\r
<body></body>\r
</html>\r
`);
});

export default browser;
