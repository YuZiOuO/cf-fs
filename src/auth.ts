import { basicAuth } from "hono/basic-auth";
import { bearerAuth } from "hono/bearer-auth";
import { some } from "hono/combine";
import { HTTPException } from "hono/http-exception";
import { createHash } from "node:crypto";

export const auth = some(
  async (c, next) => {
    await bearerAuth({ token: c.env.ROOT_TOKEN ? [c.env.ROOT_TOKEN] : [] })(
      c,
      async () => {
        c.set("user", "root");
        await next();
      },
    );
  },
  (c) => {
    const tls = (c.req.raw.cf as IncomingRequestCfProperties | undefined)
      ?.tlsClientAuth;
    if (
      tls?.certVerified === "SUCCESS" &&
      tls.certRevoked === "0" &&
      tls.certSubjectDNRFC2253 ===
        `CN=cf-fs-host-${createHash("sha256").update(new URL(c.req.url).hostname).digest("hex").slice(0, 24)}-client`
    ) {
      c.set("user", `mtls:${tls.certSerial}`);
      return true;
    }
    return false;
  },
  async (c, next) => {
    if (!c.env.USERNAME || !c.env.PASSWORD) throw new HTTPException(401);
    await basicAuth({ username: c.env.USERNAME, password: c.env.PASSWORD })(
      c,
      async () => {
        c.set("user", `basic:${c.env.USERNAME}`);
        await next();
      },
    );
  },
);
