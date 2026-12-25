import type { Context, MiddlewareHandler } from "hono";
import { basicAuth } from "hono/basic-auth";
import { bearerAuth } from "hono/bearer-auth";
import { some } from "hono/combine";
import { HTTPException } from "hono/http-exception";
import { createHash } from "node:crypto";
import type { Cred } from "./fs";

type AuthEnv = {
  Bindings: CloudflareBindings;
  Variables: { user: string; cred: Cred };
};

export const auth = some(
  async (c: Context<AuthEnv, string>, next) => {
    await bearerAuth<AuthEnv>({
      token: c.env.ROOT_TOKEN ? [c.env.ROOT_TOKEN] : [],
    })(c, async () => {
      c.set("user", "root");
      c.set("cred", { uid: 0, gid: 0, groups: [] });
      await next();
    });
  },
  (c: Context<AuthEnv, string>) => {
    const tls = (c.req.raw.cf as IncomingRequestCfProperties | undefined)
      ?.tlsClientAuth;
    if (
      tls?.certVerified === "SUCCESS" &&
      tls.certRevoked === "0" &&
      tls.certSubjectDNRFC2253 ===
        `CN=cf-fs-host-${createHash("sha256").update(new URL(c.req.url).hostname).digest("hex").slice(0, 24)}-client`
    ) {
      c.set("user", `mtls:${tls.certSerial}`);
      c.set("cred", { uid: 0, gid: 0, groups: [] });
      return true;
    }
    return false;
  },
  async (c: Context<AuthEnv, string>, next) => {
    if (!c.env.USERNAME || !c.env.PASSWORD) throw new HTTPException(401);
    const middleware: MiddlewareHandler<AuthEnv> = basicAuth({
      username: c.env.USERNAME,
      password: c.env.PASSWORD,
    });
    await middleware(c, async () => {
      c.set("user", `basic:${c.env.USERNAME}`);
      c.set("cred", { uid: 0, gid: 0, groups: [] });
      await next();
    });
  },
);
