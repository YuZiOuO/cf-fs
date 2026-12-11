import type { ScriptUpdateParams } from "cloudflare/resources/workers/scripts";
import { randomBytes } from "node:crypto";
import { readFile } from "node:fs/promises";
import { setTimeout } from "node:timers/promises";
import type { Context } from "./context";
import { CfFsError } from "./errors";
import type { DeployOptions, Instance, InstanceOperations } from "./types";

declare const Bun: { JSONC: { parse(text: string): unknown } };

const marker = "cf-fs-managed";
const tagPrefix = "cf-fs-instance:";

export class Instances implements InstanceOperations {
  constructor(private readonly ctx: Context) {}

  async list(): Promise<Instance[]> {
    const { cloudflare, account } = await this.ctx.cf();
    const { scripts, subdomains, domains } = cloudflare.workers;
    const { result } = await scripts.list({
      ...account,
      tags: `${marker}:yes`,
    });
    const instances = result.flatMap(({ id, tags }) => {
      const tag = tags
        ?.find((tag) => tag.startsWith(tagPrefix))
        ?.slice(tagPrefix.length);
      return tag && id === this.ctx.util().workerName(tag) ? [{ id, tag }] : [];
    });
    if (instances.length === 0) return [];

    const [{ subdomain }, { result: domainBindings }] = await Promise.all([
      subdomains.get(account),
      domains.list(account),
    ]);
    const domainsByWorker = Map.groupBy(
      domainBindings,
      ({ service }) => service,
    );
    return instances.map(({ id, tag }) => ({
      tag,
      worker: id,
      url: `https://${id}.${subdomain}.workers.dev`,
      customDomains:
        domainsByWorker.get(id)?.map(({ hostname }) => hostname) ?? [],
    }));
  }

  async deploy({ tag, username, password }: DeployOptions): Promise<Instance> {
    const { cloudflare, account } = await this.ctx.cf();
    const { scripts } = cloudflare.workers;
    const worker = this.ctx.util().workerName(tag);
    const { result } = await scripts.list(account);
    const exists = result.some(({ id }) => id === worker);
    if (!exists && (username === undefined || password === undefined))
      throw new Error(
        "Username and password are required when creating an instance.",
      );
    const existingBindings = exists
      ? ((await scripts.scriptAndVersionSettings.get(worker, account))
          .bindings ?? [])
      : [];
    const existingR2Bindings = existingBindings.flatMap((b) =>
      b.type === "r2_bucket"
        ? [
            {
              name: b.name,
              type: "r2_bucket" as const,
              bucket_name: b.bucket_name,
            },
          ]
        : [],
    );
    const existingRootToken = existingBindings.find(
      (b) => b.type === "plain_text" && b.name === "ROOT_TOKEN",
    );
    const rootToken =
      existingRootToken?.type === "plain_text" && existingRootToken.text
        ? existingRootToken.text
        : randomBytes(32).toString("hex");

    const { durable_objects, ...config } = Bun.JSONC.parse(
      await readFile(this.ctx.util().assetPath("wrangler.jsonc"), "utf8"),
    ) as Pick<
      ScriptUpdateParams.Metadata,
      | "compatibility_date"
      | "compatibility_flags"
      | "exports"
      | "observability"
      | "placement"
    > & {
      durable_objects: { bindings: { name: string; class_name: string }[] };
    };

    const form = new FormData();
    form.set(
      "index.js",
      new Blob([await readFile(this.ctx.util().assetPath("dist/index.js"))], {
        type: "application/javascript+module",
      }),
      "index.js",
    );
    form.set(
      "metadata",
      JSON.stringify({
        compatibility_date: config.compatibility_date,
        compatibility_flags: config.compatibility_flags,
        exports: config.exports,
        observability: config.observability,
        placement: config.placement,
        main_module: "index.js",
        tags: [marker, `${tagPrefix}${tag}`],
        bindings: [
          ...durable_objects.bindings.map((binding) => ({
            ...binding,
            type: "durable_object_namespace" as const,
          })),
          ...existingR2Bindings,
          { name: "ROOT_TOKEN", type: "plain_text", text: rootToken },
          ...Object.entries({ USERNAME: username, PASSWORD: password }).map(
            ([name, text]) =>
              text === undefined
                ? { name, type: "inherit" as const }
                : { name, type: "secret_text" as const, text },
          ),
        ],
      } satisfies ScriptUpdateParams.Metadata),
    );
    const { subdomain } = await cloudflare.workers.subdomains.get(account);
    await cloudflare.put(
      `/accounts/${account.account_id}/workers/scripts/${worker}`,
      { body: form },
    );
    await scripts.subdomain.create(worker, { ...account, enabled: true });
    const { result: domainBindings } =
      await cloudflare.workers.domains.list(account);
    return {
      tag,
      worker,
      url: `https://${worker}.${subdomain}.workers.dev`,
      customDomains: domainBindings
        .filter(({ service }) => service === worker)
        .map(({ hostname }) => hostname),
    };
  }

  async destroy(tag: string): Promise<void> {
    const { cloudflare, account } = await this.ctx.cf();
    const { scripts } = cloudflare.workers;
    const { buckets } = cloudflare.r2;
    const worker = this.ctx.util().workerName(tag);
    const { result } = await scripts.list({
      ...account,
      tags: `${marker}:yes`,
    });
    if (
      !result.some(
        ({ id, tags }) => id === worker && tags?.includes(`${tagPrefix}${tag}`),
      )
    )
      throw new CfFsError(
        "instance_not_found",
        `No managed instance found for tag "${tag}".`,
      );

    const { bindings } = await scripts.scriptAndVersionSettings.get(
      worker,
      account,
    );
    const managedBuckets = [
      ...new Set(
        (bindings ?? []).flatMap((b) =>
          b.type === "r2_bucket" && b.bucket_name.startsWith(`${worker}-`)
            ? [b.bucket_name]
            : [],
        ),
      ),
    ];

    await scripts.delete(worker, account);
    for (const bucket of managedBuckets) {
      const path = `/accounts/${account.account_id}/r2/buckets/${bucket}/jobs`;
      let { result: job } = await cloudflare.post<{
        result: { id: string; status: string };
      }>(path, { body: { jobType: "prefixDelete", prefix: "" } });
      while (job.status === "ENQUEUED" || job.status === "RUNNING") {
        await setTimeout(1000);
        ({ result: job } = await cloudflare.get<{ result: typeof job }>(
          `${path}/${job.id}`,
        ));
      }
      if (job.status !== "COMPLETED")
        throw new CfFsError(
          "cleanup_failed",
          `R2 bucket cleanup failed for ${bucket}: ${job.status}`,
        );
      await buckets.delete(bucket, account);
    }
  }
}
