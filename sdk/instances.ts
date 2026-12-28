import type { ScriptUpdateParams } from "cloudflare/resources/workers/scripts";
import { randomBytes } from "node:crypto";
import { setTimeout } from "node:timers/promises";
import { z } from "zod";
import pkg from "../package.json" with { type: "json" };
import { procedure, workerBundle, workerConfig, workerName } from "./context";

const marker = "cf-fs-managed";
const tagPrefix = "cf-fs-instance:";
const versionPrefix = "cf-fs-version:";

export const instanceSchema = z.object({
  tag: z.string(),
  worker: z.string(),
  url: z.string(),
  customDomains: z.array(z.string()),
  version: z.string(),
});

export const instances = {
  list: procedure
    .input(z.void())
    .output(z.array(instanceSchema))
    .handler(async ({ context }) => {
      const { cloudflare, account } = await context.cf();
      const { scripts, subdomains, domains } = cloudflare.workers;
      const { result } = await scripts.list({
        ...account,
        tags: `${marker}:yes`,
      });
      const managed = result.flatMap(({ id, tags }) => {
        const tag = tags
          ?.find((value) => value.startsWith(tagPrefix))
          ?.slice(tagPrefix.length);
        const version =
          tags
            ?.find((value) => value.startsWith(versionPrefix))
            ?.slice(versionPrefix.length) ?? "";
        return tag && id === workerName(tag) ? [{ id, tag, version }] : [];
      });
      if (managed.length === 0) return [];

      const [{ subdomain }, { result: domainBindings }] = await Promise.all([
        subdomains.get(account),
        domains.list(account),
      ]);
      const domainsByWorker = Map.groupBy(
        domainBindings,
        ({ service }) => service,
      );
      return managed.map(({ id, tag, version }) => ({
        tag,
        worker: id,
        url: `https://${id}.${subdomain}.workers.dev`,
        customDomains:
          domainsByWorker.get(id)?.map(({ hostname }) => hostname) ?? [],
        version,
      }));
    }),

  deploy: procedure
    .input(
      z.object({
        tag: z.string().min(1),
        basicAuth: z
          .object({
            username: z.string().min(1),
            password: z.string().min(1),
          })
          .optional(),
      }),
    )
    .output(instanceSchema)
    .handler(async ({ context, input }) => {
      const { tag, basicAuth } = input;
      const { cloudflare, account } = await context.cf();
      const { scripts } = cloudflare.workers;
      const worker = workerName(tag);
      const { result } = await scripts.list(account);
      const exists = result.some(({ id }) => id === worker);
      const existingBindings = exists
        ? ((await scripts.scriptAndVersionSettings.get(worker, account))
            .bindings ?? [])
        : [];
      const existingR2Bindings = existingBindings.flatMap((binding) =>
        binding.type === "r2_bucket"
          ? [
              {
                name: binding.name,
                type: "r2_bucket" as const,
                bucket_name: binding.bucket_name,
              },
            ]
          : [],
      );
      const form = new FormData();
      form.set(
        "index.js",
        new Blob([workerBundle], {
          type: "application/javascript+module",
        }),
        "index.js",
      );
      form.set(
        "metadata",
        JSON.stringify({
          compatibility_date: workerConfig.compatibilityDate,
          compatibility_flags: workerConfig.compatibilityFlags,
          exports:
            workerConfig.exports as ScriptUpdateParams.Metadata["exports"],
          placement:
            workerConfig.placement as ScriptUpdateParams.Metadata["placement"],
          main_module: "index.js",
          annotations: {
            "workers/message": `Deployed via cf-fs v${pkg.version}`,
          },
          tags: [
            marker,
            `${tagPrefix}${tag}`,
            `${versionPrefix}${pkg.version}`,
          ],
          bindings: [
            ...existingR2Bindings,
            {
              name: "CF_ACCOUNT_ID",
              type: "plain_text" as const,
              text: account.account_id,
            },
            existingBindings.some((b) => b.name === "SIGNING_KEY")
              ? { name: "SIGNING_KEY", type: "inherit" as const }
              : {
                  name: "SIGNING_KEY",
                  type: "secret_text" as const,
                  text: randomBytes(32).toString("hex"),
                },
            ...(basicAuth
              ? [
                  {
                    name: "USERNAME",
                    type: "secret_text" as const,
                    text: basicAuth.username,
                  },
                  {
                    name: "PASSWORD",
                    type: "secret_text" as const,
                    text: basicAuth.password,
                  },
                ]
              : existingBindings
                  .filter((b) => b.name === "USERNAME" || b.name === "PASSWORD")
                  .map(({ name }) => ({ name, type: "inherit" as const }))),
          ],
        } satisfies ScriptUpdateParams.Metadata),
      );
      const { subdomain } = await cloudflare.workers.subdomains.get(account);
      await cloudflare.put(
        `/accounts/${account.account_id}/workers/scripts/${worker}`,
        { body: form },
      );
      await scripts.subdomain.create(worker, { ...account, enabled: true });
      context.clearInstanceCache(tag);
      const { result: domainBindings } =
        await cloudflare.workers.domains.list(account);
      return {
        tag,
        worker,
        url: `https://${worker}.${subdomain}.workers.dev`,
        customDomains: domainBindings
          .filter(({ service }) => service === worker)
          .map(({ hostname }) => hostname),
        version: pkg.version,
      };
    }),

  destroy: procedure
    .errors({
      INSTANCE_NOT_FOUND: { status: 404 },
      R2_CLEANUP_FAILED: { status: 502 },
    })
    .input(z.object({ tag: z.string().min(1) }))
    .output(z.void())
    .handler(async ({ context, input, errors }) => {
      const { tag } = input;
      const { cloudflare, account } = await context.cf();
      const { scripts } = cloudflare.workers;
      const { buckets } = cloudflare.r2;
      const worker = workerName(tag);
      const { result } = await scripts.list({
        ...account,
        tags: `${marker}:yes`,
      });
      if (
        !result.some(
          ({ id, tags }) =>
            id === worker && tags?.includes(`${tagPrefix}${tag}`),
        )
      )
        throw errors.INSTANCE_NOT_FOUND({
          message: `No managed instance found for tag "${tag}".`,
        });

      const { bindings } = await scripts.scriptAndVersionSettings.get(
        worker,
        account,
      );
      const managedBuckets = [
        ...new Set(
          (bindings ?? []).flatMap((binding) =>
            binding.type === "r2_bucket" &&
            binding.bucket_name.startsWith(`${worker}-`)
              ? [binding.bucket_name]
              : [],
          ),
        ),
      ];

      await scripts.delete(worker, account);
      context.clearInstanceCache(tag);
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
          throw errors.R2_CLEANUP_FAILED({
            message: `R2 bucket cleanup failed for ${bucket}: ${job.status}`,
          });
        await buckets.delete(bucket, account);
      }
    }),
};
