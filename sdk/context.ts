import Cloudflare from "cloudflare";
import { createHash } from "node:crypto";
import { join } from "node:path";
import type { ClientOptions } from "./types";

export class CfFsContext {
  readonly options: ClientOptions;

  constructor(options: ClientOptions) {
    this.options = options;
  }

  async cfClient(): Promise<Cloudflare> {
    const { token } = await this.options.auth();
    return new Cloudflare({
      apiToken: token,
      apiKey: null,
      apiEmail: null,
      userServiceKey: null,
      baseURL: "https://api.cloudflare.com/client/v4",
      maxRetries: 0,
    });
  }

  async cfAccount(): Promise<{ account_id: string }> {
    const { accountId } = await this.options.auth();
    return { account_id: accountId };
  }

  util() {
    return {
      workerName: (tag: string) =>
        `cf-fs-${createHash("sha256").update(tag).digest("hex").slice(0, 32)}`,
      assetPath: (name: string) => join(import.meta.dirname, "..", name),
    };
  }
}
