import { Hono } from "hono";
import { auth } from "./auth";
import webdav from "./apps/webdav";
import browser from "./apps/browser";
import download from "./apps/download";
import upload from "./apps/upload";
import bash from "./apps/bash";
import share from "./apps/share";
import { VirtualFileSystem, type Cred, type IVirtualFileSystem } from "./fs";

const app = new Hono<{
  Variables: {
    cred: Cred;
    fs: IVirtualFileSystem;
  };
}>()
  .use("*", auth, (c, next) => {
    c.set("fs", new VirtualFileSystem(c.get("cred")));
    return next();
  })
  .route("/__cf_fs/bash", bash)
  .route("/__cf_fs/share", share)
  .route("/", upload)
  .route("/", download)
  .route("/", browser)
  .route("/", webdav);

export { DurableObjectSuperBlockState } from "./drivers";
export { LockManager, MountManager } from "./fs";

export default app;
