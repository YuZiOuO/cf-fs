import { basicAuth } from "hono/basic-auth";
import { bearerAuth } from "hono/bearer-auth";
import { some } from "hono/combine";
import { Hono, type Context, type MiddlewareHandler } from "hono";
import { createHash } from "node:crypto";
import webdav from "./apps/webdav";
import browser from "./apps/browser";
import download from "./apps/download";
import upload from "./apps/upload";
import shell from "./apps/shell";
import { createFileSystem, type IVirtualFileSystem } from "./fs";

const rootAuth: MiddlewareHandler<{ Bindings: CloudflareBindings }> = (
  c,
  next,
) =>
  bearerAuth<{ Bindings: CloudflareBindings }>({
    token: c.env.ROOT_TOKEN ? [c.env.ROOT_TOKEN] : [],
  })(c, next);

const mtlsAuth = (c: Context) => {
  const tls = (c.req.raw.cf as IncomingRequestCfProperties | undefined)
    ?.tlsClientAuth;
  return (
    tls?.certVerified === "SUCCESS" &&
    tls.certRevoked === "0" &&
    tls.certSubjectDNRFC2253 ===
      `CN=cf-fs-host-${createHash("sha256").update(new URL(c.req.url).hostname).digest("hex").slice(0, 24)}-client`
  );
};

const passwordAuth: MiddlewareHandler<{ Bindings: CloudflareBindings }> = (
  c,
  next,
) => basicAuth({ username: c.env.USERNAME, password: c.env.PASSWORD })(c, next);

const app = new Hono<{
  Bindings: CloudflareBindings;
  Variables: { fs: IVirtualFileSystem };
}>()
  .use("*", (c, next) => {
    c.set("fs", createFileSystem(c.env));
    return next();
  })
  .use("/__cf_fs/shell/*", rootAuth)
  .route("/__cf_fs/shell", shell)
  .use("*", some(rootAuth, mtlsAuth, passwordAuth))
  .route("/", upload)
  .route("/", download)
  .route("/", browser)
  .route("/", webdav);

export { DurableObjectSuperBlockState } from "./drivers";
export { LockManager, MountManager } from "./fs";

export default app;
