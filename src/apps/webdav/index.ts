import { httpServerHandler } from "cloudflare:node";
import { env } from "cloudflare:workers";
import { Hono } from "hono";
import { createServer } from "nephele";
import { AsyncLocalStorage } from "node:async_hooks";
import type { Cred, VirtualFileSystem } from "../../fs/interface";
import { VfsAdapter } from "./adapter";

const streams = new AsyncLocalStorage<{
  fs: VirtualFileSystem;
  user: string;
  input: ReadableStream<Uint8Array> | null;
  output?: ReadableStream<Uint8Array>;
  adapter?: VfsAdapter;
}>();

const bridge = httpServerHandler(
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
    .listen(0)
    .address() as { port: number },
);

export default new Hono<{
  Variables: { fs: VirtualFileSystem; cred: Cred };
}>().all("*", (c) => {
  const cred = c.get("cred");
  if (cred.uid === 65534 && cred.gid === 65534 && !cred.groups?.length)
    return new Response("Unauthorized", {
      status: 401,
      headers: { "WWW-Authenticate": 'Basic realm="WebDAV"' },
    });
  return streams.run(
    { fs: c.get("fs"), user: String(cred.uid), input: c.req.raw.body },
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
        env,
        c.executionCtx as ExecutionContext,
      );
      const state = streams.getStore()!;
      return state.output ? new Response(state.output, response) : response;
    },
  );
});
