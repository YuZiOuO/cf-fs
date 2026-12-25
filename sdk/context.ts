import { os } from "@orpc/server";
import Cloudflare from "cloudflare";
import { createHash } from "node:crypto";
import workerBundle from "../.cloudflare/output/v1/workers/default/bundle/index.js" with { type: "text" };
import workerConfig from "../.cloudflare/output/v1/workers/default/worker.config.json";

export { workerBundle, workerConfig };

export interface AuthContext {
  accountId: string;
  token: string;
}

export interface ClientOptions {
  auth: () => AuthContext | Promise<AuthContext>;
}

export const workerName = (tag: string) =>
  `cf-fs-${createHash("sha256").update(tag).digest("hex").slice(0, 32)}`;

export function createContext(options: ClientOptions) {
  const cache = new Map<string, { worker: string; baseUrl: string }>();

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

  async function getInstance(tag: string, opts?: { refresh?: boolean }) {
    if (!opts?.refresh) {
      const cached = cache.get(tag);
      if (cached) return cached;
    }
    const { cloudflare, account } = await cf();
    const worker = workerName(tag);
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
    };
    cache.set(tag, resolved);
    return resolved;
  }

  function clearInstanceCache(tag?: string) {
    if (tag === undefined) cache.clear();
    else cache.delete(tag);
  }

  return { options, cf, getInstance, clearInstanceCache };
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
          message:
            err.cause instanceof Error
              ? `${err.message} (${err.cause.message})`
              : err.message,
          cause: err,
        });
      throw err;
    }
  });
