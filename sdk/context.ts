import { ORPCError, os } from "@orpc/server";
import Cloudflare from "cloudflare";
import type { ScriptUpdateParams } from "cloudflare/resources/workers/scripts";
import { createHash } from "node:crypto";
import workerBundle from "../dist/index.js" with { type: "file" };
import wranglerConfig from "../wrangler.jsonc" with { type: "file" };

export interface AuthContext {
  accountId: string;
  token: string;
}

export interface ClientOptions {
  auth: () => AuthContext | Promise<AuthContext>;
}

export type WranglerConfig = Pick<
  ScriptUpdateParams.Metadata,
  | "compatibility_date"
  | "compatibility_flags"
  | "exports"
  | "observability"
  | "placement"
> & {
  durable_objects: { bindings: { name: string; class_name: string }[] };
};

export const workerName = (tag: string) =>
  `cf-fs-${createHash("sha256").update(tag).digest("hex").slice(0, 32)}`;

export const asset = (name: "dist/index.js" | "wrangler.jsonc") => {
  switch (name) {
    case "dist/index.js":
      return Bun.file(workerBundle as string);
    case "wrangler.jsonc":
      return Bun.file(wranglerConfig as string);
  }
};

export function createContext(options: ClientOptions) {
  const cache = new Map<
    string,
    {
      worker: string;
      baseUrl: string;
      rootToken: string;
      bindings: NonNullable<
        Awaited<
          ReturnType<
            Cloudflare["workers"]["scripts"]["scriptAndVersionSettings"]["get"]
          >
        >["bindings"]
      >;
    }
  >();

  async function cf() {
    const { token, accountId } = await options.auth();
    return {
      cloudflare: new Cloudflare({
        apiToken: token,
        apiKey: null,
        apiEmail: null,
        userServiceKey: null,
        baseURL: "https://api.cloudflare.com/client/v4",
        maxRetries: 0,
      }),
      account: { account_id: accountId },
    };
  }

  async function fetchOrThrow(
    input: RequestInfo | URL,
    init?: RequestInit,
    label = "Request",
  ): Promise<Response> {
    const response = await fetch(input, init);
    if (!response.ok)
      throw new ORPCError("UPSTREAM_FAILED", {
        status: 502,
        defined: true,
        message: `${label} failed (${response.status}): ${(await response.text()) || response.statusText}`,
      });
    return response;
  }

  async function instance(
    tag: string,
    opts?: {
      cf?: { cloudflare: Cloudflare; account: { account_id: string } };
      refresh?: boolean;
    },
  ) {
    if (!opts?.refresh) {
      const cached = cache.get(tag);
      if (cached) return cached;
    }
    const { cloudflare, account } = opts?.cf ?? (await cf());
    const worker = workerName(tag);
    const { bindings = [] } =
      await cloudflare.workers.scripts.scriptAndVersionSettings.get(
        worker,
        account,
      );
    const rootToken = bindings.find(
      (b) => b.type === "plain_text" && b.name === "ROOT_TOKEN",
    );
    if (rootToken?.type !== "plain_text" || !rootToken.text)
      throw new ORPCError("INSTANCE_NOT_READY", {
        status: 412,
        defined: true,
        message: `Instance "${tag}" is missing ROOT_TOKEN. Run \`cf-fs deploy\` to update it.`,
      });
    const [{ subdomain }, { result: domains }] = await Promise.all([
      cloudflare.workers.subdomains.get(account),
      cloudflare.workers.domains.list(account),
    ]);
    const customDomain = domains.find(({ service }) => service === worker);
    const resolved = {
      worker,
      baseUrl: customDomain
        ? `https://${customDomain.hostname}`
        : `https://${worker}.${subdomain}.workers.dev`,
      rootToken: rootToken.text,
      bindings,
    };
    cache.set(tag, resolved);
    return resolved;
  }

  function invalidate(tag?: string) {
    if (tag === undefined) cache.clear();
    else cache.delete(tag);
  }

  return { options, cf, fetch: fetchOrThrow, instance, invalidate };
}

export type Context = ReturnType<typeof createContext>;

export const procedure = os
  .$context<Context>()
  .errors({
    UNAUTHORIZED: {},
    CLOUDFLARE_API_ERROR: { status: 502 },
  })
  .use(async ({ next, errors }) => {
    try {
      return await next();
    } catch (err) {
      if (err instanceof Cloudflare.APIError)
        throw errors.CLOUDFLARE_API_ERROR({
          message: err.message,
          cause: err,
        });
      throw err;
    }
  });
