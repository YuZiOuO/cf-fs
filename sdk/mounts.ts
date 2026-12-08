import Cloudflare from "cloudflare";
import { hc } from "hono/client";
import { createHash } from "node:crypto";
import { readFile } from "node:fs/promises";
import type { MountsAppType } from "../src/apps/mounts";
import type { CfFsContext } from "./context";
import { CfFsError } from "./errors";
import type { Mount, MountOperations, MountOptions } from "./types";

declare const Bun: { JSONC: { parse(text: string): unknown } };

export class MountOps implements MountOperations {
  constructor(private readonly ctx: CfFsContext) {}

  async list(tag: string): Promise<Mount[]> {
    const { client, bindings } = await this.instanceClient(tag);
    const records = await (await client.index.$get()).json();
    const r2Buckets = new Map(
      bindings.flatMap((b) =>
        b.type === "r2_bucket" ? [[b.name, b.bucket_name] as const] : [],
      ),
    );
    return records.flatMap((record): Mount[] =>
      record.config.type === "r2"
        ? [
            {
              path: record.path,
              type: "r2",
              binding: record.config.binding,
              bucket:
                r2Buckets.get(record.config.binding) ?? record.config.binding,
            },
          ]
        : [
            {
              path: record.path,
              type: "s3",
              endpoint: record.config.endpoint,
              bucket: record.config.bucket,
              ...(record.config.region ? { region: record.config.region } : {}),
            },
          ],
    );
  }

  async mount(options: MountOptions): Promise<Mount> {
    const cloudflare = await this.ctx.cfClient();
    const account = await this.ctx.cfAccount();
    const { client, bindings, worker } = await this.instanceClient(
      options.tag,
      cloudflare,
    );

    if (options.type === "r2") {
      const name = options.name ?? "default";
      const bucket = `${worker}-${name}`;
      if (!/^[a-z0-9][a-z0-9-]*$/.test(name) || bucket.length > 63)
        throw new CfFsError(
          "invalid_bucket_name",
          `Invalid R2 bucket name suffix "${name}" (use lowercase letters, digits, hyphens; max ${63 - worker.length - 1} chars).`,
        );
      const binding = `R2_${createHash("sha256").update(bucket).digest("hex").slice(0, 16)}`;

      try {
        await cloudflare.r2.buckets.get(bucket, account);
      } catch (err) {
        if (!(err instanceof Cloudflare.NotFoundError)) throw err;
        await cloudflare.r2.buckets.create({ ...account, name: bucket });
      }
      await cloudflare.r2.buckets.lifecycle.update(bucket, {
        ...account,
        rules: [
          {
            id: "abort-incomplete-multipart",
            enabled: true,
            conditions: { prefix: "" },
            abortMultipartUploadsTransition: {
              condition: { type: "Age", maxAge: 24 * 60 * 60 },
            },
          },
        ],
      });

      if (!bindings.some((b) => b.type === "r2_bucket" && b.name === binding)) {
        const { exports } = Bun.JSONC.parse(
          await readFile(this.ctx.util().assetPath("wrangler.jsonc"), "utf8"),
        ) as { exports: Record<string, unknown> };
        const form = new FormData();
        form.set(
          "settings",
          JSON.stringify({
            exports,
            bindings: [
              ...bindings.map(({ name }) => ({ name, type: "inherit" })),
              { name: binding, type: "r2_bucket", bucket_name: bucket },
            ],
          }),
        );
        await cloudflare.patch(
          `/accounts/${account.account_id}/workers/scripts/${worker}/settings`,
          { body: form },
        );
      }

      await client.index.$post({
        json: { path: options.path, config: { type: "r2", binding } },
      });
      return { path: options.path, type: "r2", binding, bucket };
    }

    await client.index.$post({
      json: {
        path: options.path,
        config: {
          type: "s3",
          endpoint: options.endpoint,
          bucket: options.bucket,
          accessKeyId: options.accessKeyId,
          accessKeySecret: options.accessKeySecret,
          ...(options.region ? { region: options.region } : {}),
        },
      },
    });
    return {
      path: options.path,
      type: "s3",
      endpoint: options.endpoint,
      bucket: options.bucket,
      ...(options.region ? { region: options.region } : {}),
    };
  }

  async unmount({ tag, path }: { tag: string; path: string }): Promise<void> {
    const { client } = await this.instanceClient(tag);
    await client.index.$delete({ query: { path } });
  }

  private async instanceClient(tag: string, cf?: Cloudflare) {
    const cloudflare = cf ?? (await this.ctx.cfClient());
    const account = await this.ctx.cfAccount();
    const worker = this.ctx.util().workerName(tag);
    const { bindings = [] } =
      await cloudflare.workers.scripts.scriptAndVersionSettings.get(
        worker,
        account,
      );
    const rootToken = bindings.find(
      (b) => b.type === "plain_text" && b.name === "ROOT_TOKEN",
    );
    if (rootToken?.type !== "plain_text" || !rootToken.text)
      throw new CfFsError(
        "missing_root_token",
        `Instance "${tag}" is missing ROOT_TOKEN. Run \`cf-fs deploy\` to update it.`,
      );
    const [{ subdomain }, { result: domains }] = await Promise.all([
      cloudflare.workers.subdomains.get(account),
      cloudflare.workers.domains.list(account),
    ]);
    const customDomain = domains.find(({ service }) => service === worker);
    const client = hc<MountsAppType>(
      customDomain
        ? `https://${customDomain.hostname}/__cf_fs/mounts`
        : `https://${worker}.${subdomain}.workers.dev/__cf_fs/mounts`,
      {
        headers: { Authorization: `Bearer ${rootToken.text}` },
        fetch: async (input: RequestInfo | URL, init?: RequestInit) => {
          const res = await fetch(input, init);
          if (!res.ok)
            throw new CfFsError(
              "mount_request_failed",
              `Mount request failed (${res.status}): ${(await res.text()) || res.statusText}`,
            );
          return res;
        },
      },
    );
    return { client, bindings, worker };
  }
}
