import { env } from "cloudflare:workers";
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
  Variables: { cred: Cred };
};

function createTokenAuth(): MiddlewareHandler<AuthEnv> {
  const cache = new LRUCache<string, true, string>({
    max: 100,
    ttl: 300_000,
    fetchMethod: async (_key, _stale, { context: token }) => {
      const res = await fetch(
        `https://api.cloudflare.com/client/v4/accounts/${env.CF_ACCOUNT_ID}/workers/scripts`,
        { headers: { Authorization: `Bearer ${token}` } },
      );
      await res.body?.cancel();
      return res.ok || undefined;
    },
  });

  const verifyToken = async (token: string, c: Context<AuthEnv>) => {
    if (!token) return false;
    try {
      const { uid, gid, groups } = (await verify(
        token,
        env.SIGNING_KEY,
        "HS256",
      )) as unknown as Cred;
      c.set("cred", { uid, gid, groups });
      return true;
    } catch {
      const key = createHash("sha256")
        .update(`${env.CF_ACCOUNT_ID}:${token}`)
        .digest("hex");
      if (!(await cache.fetch(key, { context: token }))) return false;
      c.set("cred", { uid: 0, gid: 0, groups: [] });
      return true;
    }
  };

  return some(
    bearerAuth<AuthEnv>({ verifyToken }),
    basicAuth({
      verifyUser: (_username, password, c: Context<AuthEnv>) =>
        verifyToken(password, c),
    }),
    async (c: Context<AuthEnv, string>, next) => {
      const token = c.req.query("token");
      if (!token || !(await verifyToken(token, c)))
        throw new HTTPException(401);
      await next();
    },
  );
}

function createMtlsAuth(): MiddlewareHandler<AuthEnv> {
  return async (c, next) => {
    const tls = (c.req.raw.cf as IncomingRequestCfProperties | undefined)
      ?.tlsClientAuth;
    if (
      tls?.certVerified !== "SUCCESS" ||
      tls.certRevoked !== "0" ||
      tls.certSubjectDNRFC2253 !==
        `CN=cf-fs-host-${createHash("sha256").update(new URL(c.req.url).hostname).digest("hex").slice(0, 24)}-client`
    )
      throw new HTTPException(401);
    c.set("cred", { uid: 0, gid: 0, groups: [] });
    await next();
  };
}

function createBasicAuth(): MiddlewareHandler<AuthEnv> {
  return basicAuth({
    verifyUser: (username, password, c) => {
      if (
        !env.USERNAME ||
        !env.PASSWORD ||
        username !== env.USERNAME ||
        password !== env.PASSWORD
      )
        return false;
      c.set("cred", { uid: 0, gid: 0, groups: [] });
      return true;
    },
  });
}

function createAnonymousAuth(): MiddlewareHandler<AuthEnv> {
  return async (c, next) => {
    c.set("cred", { uid: 65534, gid: 65534, groups: [] });
    await next();
  };
}

export const auth = some(
  createBasicAuth(),
  createTokenAuth(),
  createMtlsAuth(),
  createAnonymousAuth(),
);
