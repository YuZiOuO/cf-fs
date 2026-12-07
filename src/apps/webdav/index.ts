import { httpServerHandler } from "cloudflare:node";
import { env } from "cloudflare:workers";
import { Hono } from "hono";
import { createServer } from "nephele";
import { createFileSystem } from "../../fs";
import { decodePath, isWithin } from "../../path";
import { VfsAdapter } from "./adapter";

const port = 3000;
createServer(
  {
    adapter: (request) =>
      Promise.resolve(
        new VfsAdapter(createFileSystem(env).userOperations, request),
      ),
    authenticator: {
      authenticate: () => Promise.resolve({ username: env.USERNAME }),
      cleanAuthentication: () => Promise.resolve(),
    },
  },
  { compression: false },
)
  .enable("trust proxy")
  .listen(port);
const bridge = httpServerHandler(port);

export default new Hono<{ Bindings: CloudflareBindings }>()
  .delete("*", async (c, next) => {
    const path = decodePath(new URL(c.req.url).pathname);
    const mounts = await createFileSystem(c.env).listMounts();
    if (mounts.some((m) => isWithin(m.path, path)))
      return c.text("Forbidden", 403);
    return next();
  })
  .all("*", (c) => {
    const url = new URL(c.req.url);
    const headers = new Headers(c.req.raw.headers);
    headers.set("X-Forwarded-Proto", url.protocol.slice(0, -1));
    headers.set("X-Forwarded-Host", url.host);
    return bridge.fetch!(
      new Request(c.req.raw, { headers }),
      c.env,
      c.executionCtx as ExecutionContext,
    );
  });
