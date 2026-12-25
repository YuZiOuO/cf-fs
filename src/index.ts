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
  Variables: {
    cred: Cred;
    fs: IVirtualFileSystem;
  };
}>()
  .use("*", auth, (c, next) => {
    c.set("fs", createFileSystem(c.env, c.get("cred")));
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
