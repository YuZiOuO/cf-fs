import { httpServerHandler } from "cloudflare:node";
import { Hono } from "hono";
import { createServer } from "nephele";
import { AsyncLocalStorage } from "node:async_hooks";
import type { VirtualFileSystem } from "../../fs/interface";
import * as vPath from "../../vPath";
import { VfsAdapter } from "./adapter";

const streams = new AsyncLocalStorage<{
  fs: VirtualFileSystem;
  user: string;
  input: ReadableStream<Uint8Array> | null;
  output?: ReadableStream<Uint8Array>;
  adapter?: VfsAdapter;
}>();

const port = 3000;
createServer(
  {
    adapter: (request) => {
      const state = streams.getStore()!;
      if (state.adapter) return Promise.resolve(state.adapter);
      const response = request.res!;
      Object.defineProperty(response, "__webBody", {
        set(body: ReadableStream<Uint8Array>) {
          state.output = body;
          response.end();
        },
      });
      return Promise.resolve(
        (state.adapter = new VfsAdapter(state.fs, request, state.input)),
      );
    },
    authenticator: {
      authenticate: () =>
        Promise.resolve({ username: streams.getStore()!.user }),
      cleanAuthentication: () => Promise.resolve(),
    },
  },
  { compression: false },
)
  .enable("trust proxy")
  .listen(port);
const bridge = httpServerHandler(port);

export default new Hono<{
  Bindings: CloudflareBindings;
  Variables: { fs: VirtualFileSystem; user: string };
}>()
  .delete("*", async (c, next) => {
    const path = vPath.fromPathname(new URL(c.req.url).pathname);
    const mounts = await c.get("fs").listMounts();
    if (mounts.some((m) => vPath.isWithin(m.path, path)))
      return c.text("Forbidden", 403);
    return next();
  })
  .all("*", (c) =>
    streams.run(
      { fs: c.get("fs"), user: c.get("user"), input: c.req.raw.body },
      async () => {
        const url = new URL(c.req.url);
        const headers = new Headers(c.req.raw.headers);
        headers.set("X-Forwarded-Proto", url.protocol.slice(0, -1));
        headers.set("X-Forwarded-Host", url.host);
        // PUT is consumed by the adapter directly, so the bridge must not lock its body.
        const response = await bridge.fetch!(
          new Request(c.req.url, {
            method: c.req.method,
            headers,
            body: c.req.method === "PUT" ? null : c.req.raw.body,
          }) as Request<unknown, IncomingRequestCfProperties>,
          c.env,
          c.executionCtx as ExecutionContext,
        );
        const state = streams.getStore()!;
        return state.output ? new Response(state.output, response) : response;
      },
    ),
  );
