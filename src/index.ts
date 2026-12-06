import { basicAuth } from "hono/basic-auth";
import { Hono } from "hono";
import { createHash } from "node:crypto";
import webdav from "./apps/webdav";
import browser from "./apps/browser";
import upload from "./apps/upload";

const app = new Hono<{ Bindings: CloudflareBindings }>();
app.use("*", (c, next) => {
  const tls = (c.req.raw.cf as IncomingRequestCfProperties | undefined)
    ?.tlsClientAuth;
  if (
    tls?.certVerified === "SUCCESS" &&
    tls.certRevoked === "0" &&
    tls.certSubjectDNRFC2253 ===
      `CN=cf-fs-host-${createHash("sha256").update(new URL(c.req.url).hostname).digest("hex").slice(0, 24)}-client`
  )
    return next();

  return basicAuth({ username: c.env.USERNAME, password: c.env.PASSWORD })(
    c,
    next,
  );
});
app.route("/__cf_fs/uploads", upload).route("/", browser).route("/", webdav);

export { DurableObjectSuperBlockState } from "./drivers";
export { LockManager, MountManager } from "./fs";

export default app;
