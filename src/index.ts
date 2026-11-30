import { basicAuth } from "hono/basic-auth";
import { Hono } from "hono";
import webdav from "./webdav";
import browser from "./browser";

const app = new Hono<{ Bindings: CloudflareBindings }>();
app.use("*", (c, next) =>
  basicAuth({ username: c.env.USERNAME, password: c.env.PASSWORD })(c, next),
);
app.route("/", browser).route("/", webdav);

export { R2SuperBlockState as FileSystemState } from "./fs/r2-superblock";
export { LockServiceState } from "./fs/vfs";

export default app;
