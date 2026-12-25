import { HTTPException } from "hono/http-exception";
import { Hono } from "hono";
import { auth } from "./auth";
import webdav from "./apps/webdav";
import browser from "./apps/browser";
import download from "./apps/download";
import upload from "./apps/upload";
import shell from "./apps/shell";
import { createFileSystem, type Cred, type IVirtualFileSystem } from "./fs";

const app = new Hono<{
  Bindings: CloudflareBindings;
  Variables: { fs: IVirtualFileSystem; user: string; cred: Cred };
}>()
  .use("*", auth, (c, next) => {
    c.set("fs", createFileSystem(c.env, c.get("cred")));
    return next();
  })
  .use("/__cf_fs/shell/*", (c, next) => {
    if (c.get("user") !== "root") throw new HTTPException(401);
    return next();
  })
  .route("/__cf_fs/shell", shell)
  .route("/", upload)
  .route("/", download)
  .route("/", browser)
  .route("/", webdav);

export { DurableObjectSuperBlockState } from "./drivers";
export { LockManager, MountManager } from "./fs";

export default app;
