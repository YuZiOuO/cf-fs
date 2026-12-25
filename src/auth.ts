import type { Context, MiddlewareHandler } from "hono";
import { basicAuth } from "hono/basic-auth";
import { bearerAuth } from "hono/bearer-auth";
import { some } from "hono/combine";
import { HTTPException } from "hono/http-exception";
import { verify } from "hono/jwt";
import { LRUCache } from "lru-cache";
import { createHash } from "node:crypto";
import type { Cred } from "./fs";

type AuthEnv = {
  Bindings: CloudflareBindings;
  Variables: { cred: Cred };
};

export const auth = some(
  bearerAuth<AuthEnv>({
    verifyToken: async (token, c) => {
      try {
        const { uid, gid, groups } = (await verify(
          token,
          c.env.SIGNING_KEY,
          "HS256",
        )) as unknown as Cred;
        c.set("cred", { uid, gid, groups });
        return true;
      } catch {
        return false;
      }
    },
  }),
  ((cache) =>
    bearerAuth<AuthEnv>({
      verifyToken: async (token, c) => {
        const accountId: string = c.env.CF_ACCOUNT_ID;
        if (!accountId) return false;
        const ok = await cache.fetch(
          createHash("sha256").update(`${accountId}:${token}`).digest("hex"),
          { context: { accountId, token } },
        );
        if (!ok) return false;
        c.set("cred", { uid: 0, gid: 0, groups: [] });
        return true;
      },
    }))(
    new LRUCache<string, true, { accountId: string; token: string }>({
      max: 100,
      ttl: 300_000,
      fetchMethod: async (_key, _stale, { context: { accountId, token } }) => {
        const res = await fetch(
          `https://api.cloudflare.com/client/v4/accounts/${accountId}`,
          { headers: { Authorization: `Bearer ${token}` } },
        );
        await res.body?.cancel();
        return res.ok || undefined;
      },
    }),
  ),
  (c: Context<AuthEnv, string>) => {
    const tls = (c.req.raw.cf as IncomingRequestCfProperties | undefined)
      ?.tlsClientAuth;
    if (
      tls?.certVerified === "SUCCESS" &&
      tls.certRevoked === "0" &&
      tls.certSubjectDNRFC2253 ===
        `CN=cf-fs-host-${createHash("sha256").update(new URL(c.req.url).hostname).digest("hex").slice(0, 24)}-client`
    ) {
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
      c.set("cred", { uid: 0, gid: 0, groups: [] });
      await next();
    });
  },
  async (c: Context<AuthEnv, string>, next) => {
    c.set("cred", { uid: 65534, gid: 65534, groups: [] });
    await next();
  },
);
