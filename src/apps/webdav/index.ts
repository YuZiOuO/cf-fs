import { env } from "cloudflare:workers";
import type { Request as ExpressRequest } from "express";
import { Hono } from "hono";
import { defaults } from "nephele";
import { catchErrors } from "nephele/dist/catchErrors.js";
import { COPY } from "nephele/dist/Methods/COPY.js";
import { DELETE } from "nephele/dist/Methods/DELETE.js";
import { GET_HEAD } from "nephele/dist/Methods/GET_HEAD.js";
import { LOCK } from "nephele/dist/Methods/LOCK.js";
import { MKCOL } from "nephele/dist/Methods/MKCOL.js";
import { MOVE } from "nephele/dist/Methods/MOVE.js";
import { OPTIONS } from "nephele/dist/Methods/OPTIONS.js";
import { PROPFIND } from "nephele/dist/Methods/PROPFIND.js";
import { PROPPATCH } from "nephele/dist/Methods/PROPPATCH.js";
import { PUT } from "nephele/dist/Methods/PUT.js";
import { UNLOCK } from "nephele/dist/Methods/UNLOCK.js";
import { Readable, Writable } from "node:stream";
import { createFileSystem } from "../../fs";
import { decodePath, isWithin } from "../../path";
import { VfsAdapter } from "./adapter";

const methods = {
  COPY,
  DELETE,
  GET: GET_HEAD,
  HEAD: GET_HEAD,
  LOCK,
  MKCOL,
  MOVE,
  OPTIONS,
  PROPFIND,
  PROPPATCH,
  PUT,
  UNLOCK,
};

// Duck-typed Express request/response over Node streams. Anything not listed
// here falls through to the stream prototype, keeping the surface small.
async function handleWebDav(
  request: Request,
  username: string,
  createAdapter: (req: ExpressRequest) => VfsAdapter | Promise<VfsAdapter>,
): Promise<Response> {
  const url = new URL(request.url);
  if (url.pathname.split("/").some((s) => s === "." || s === ".."))
    return new Response("Error 400: Bad request.", { status: 400 });

  const headers: Record<string, string> = {};
  request.headers.forEach((value, key) => (headers[key.toLowerCase()] = value));

  // Lazy Node facade over the Web body: iterating it locks the stream, so it
  // must stay untouched until a Node-side consumer (XML parsing) actually
  // reads. PUT never reads it — setStream pulls req.__webBody instead.
  const req = Readable.from(
    (async function* () {
      if (request.body) yield* request.body;
    })(),
  ) as ExpressRequest & { __webBody?: ReadableStream<Uint8Array> };
  Object.assign(req, {
    __webBody: request.body ?? undefined,
    method: request.method,
    originalUrl: request.url,
    protocol: url.protocol.slice(0, -1),
    baseUrl: "",
    path: url.pathname,
    headers,
    get: (name: string) => headers[name.toLowerCase()],
    accepts: () => "application/xml",
  });  const outHeaders: Record<string, string> = {};
  // Small bodies (XML, errors) buffer here; large GET bodies bypass via
  // __webBody, so no backpressure plumbing is needed.
  const chunks: Uint8Array[] = [];
  const res: Writable & {
    statusCode: number;
    locals: {
      user: { username: string };
      [key: string]: unknown;
    };
    set: (
      fields: Record<string, string | number> | string,
      value?: string,
    ) => unknown;
    setHeader: (name: string, value: string) => unknown;
    getHeader: (name: string) => string | undefined;
    removeHeader: (name: string) => unknown;
    status: (code: number) => unknown;
    send: (content: string | Uint8Array) => unknown;
    __webBody?: ReadableStream<Uint8Array>;
  } = Object.assign(
    new Writable({
      write(chunk, _encoding, callback) {
        chunks.push(chunk);
        callback();
      },
      destroy(_error, callback) {
        callback();
      },
    }),
    {
      statusCode: 200,
      locals: {
        plugins: [],
        pluginsConfig: undefined,
        errors: [],
        debug: () => {},
        user: { username },
      },
      set(fields: Record<string, string | number> | string, value?: string) {
        if (typeof fields === "string") this.setHeader(fields, value!);
        else
          for (const [name, v] of Object.entries(fields))
            this.setHeader(name, String(v));
        return this;
      },
      setHeader(name: string, value: string) {
        outHeaders[name.toLowerCase()] = value;
        return this;
      },
      getHeader: (name: string) => outHeaders[name.toLowerCase()],
      removeHeader(name: string) {
        delete outHeaders[name.toLowerCase()];
        return this;
      },
      status(code: number) {
        this.statusCode = code;
        return this;
      },
      statusMessage: "",
      headersSent: false,
      send(content: string | Uint8Array) {
        (Writable.prototype.write as (chunk: unknown) => boolean).call(
          this,
          content,
        );
        (Writable.prototype.end as () => void).call(this);
        return this;
      },
      __webBody: undefined,
    },
  );
  const adapter = await createAdapter(req);
  Object.assign(res.locals, {
    adapter,
    adapterConfig: adapter,
    baseUrl: new URL("/", url),
  });

  await catchErrors(
    async () => {
      const Method =
        methods[request.method as keyof typeof methods] ??
        (await adapter.getMethod(request.method));
      await new Method(defaults).run(req, res as never);
      if (!res.destroyed && !res.writableEnded) res.end();
    },
    async (code, message, error) => {
      if (res.destroyed || res.writableEnded) return;
      await defaults.errorHandler(code, message, req, res as never, error);
    },
  )();

  const responseHeaders = new Headers();
  for (const [name, value] of Object.entries(outHeaders))
    if (name !== "transfer-encoding" && name !== "connection")
      responseHeaders.set(name, value);

  return new Response(
    request.method === "HEAD"
      ? null
      : (res.__webBody ??
        (Buffer.concat(chunks).length === 0 ? null : Buffer.concat(chunks))),
    { status: res.statusCode, headers: responseHeaders },
  );
}

export default new Hono<{ Bindings: CloudflareBindings }>()
  .delete("*", async (c, next) => {
    const path = decodePath(new URL(c.req.url).pathname);
    const mounts = await createFileSystem(c.env).listMounts();
    if (mounts.some((m) => isWithin(m.path, path)))
      return c.text("Forbidden", 403);
    return next();
  })
  .all("*", (c) =>
    handleWebDav(c.req.raw, env.USERNAME, (request) =>
      new VfsAdapter(createFileSystem(env).userOperations, request),
    ),
  );
