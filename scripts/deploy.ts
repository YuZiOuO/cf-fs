#!/usr/bin/env bun

import Cloudflare from "cloudflare";
import type { ScriptUpdateParams } from "cloudflare/resources/workers/scripts";
import { Command } from "commander";
import { createHash } from "node:crypto";
import { readFile } from "node:fs/promises";
import { join } from "node:path";
import { setTimeout } from "node:timers/promises";

declare const Bun: { JSONC: { parse(text: string): unknown } };

const account = { account_id: process.env.CLOUDFLARE_ACCOUNT_ID ?? "" };
const cloudflare = new Cloudflare({ maxRetries: 0 });
const { scripts } = cloudflare.workers;
const { buckets } = cloudflare.r2;
const marker = "cf-fs-managed";
const tagPrefix = "cf-fs-instance:";
const workerName = (tag: string) =>
  `cf-fs-${createHash("sha256").update(tag).digest("hex").slice(0, 32)}`;

const program = new Command("cf-fs").hook("preAction", (command) => {
  if (!account.account_id || !process.env.CLOUDFLARE_API_TOKEN)
    command.error(`Set your Cloudflare credentials:
  export CLOUDFLARE_ACCOUNT_ID="your-account-id"
  export CLOUDFLARE_API_TOKEN="your-api-token"

With Wrangler, first run \`bunx wrangler login\`. Find your account ID with
\`bunx wrangler whoami\` and copy only the token from \`bunx wrangler auth token\`.`);
});

program
  .command("list")
  .description("List managed instance tags and Worker URLs")
  .action(async () => {
    let subdomain: string | undefined;
    for await (const { id, tags } of scripts.list({
      ...account,
      tags: `${marker}:yes`,
    })) {
      const tag = tags
        ?.find((tag) => tag.startsWith(tagPrefix))
        ?.slice(tagPrefix.length);
      if (tag && id === workerName(tag)) {
        subdomain ??= (await cloudflare.workers.subdomains.get(account))
          .subdomain;
        console.log(`${tag}\thttps://${id}.${subdomain}.workers.dev`);
      }
    }
    if (subdomain === undefined) console.log("No managed instances found.");
  });

program
  .command("deploy <tag> <username> <password>")
  .description("Deploy a new instance")
  .action(async (tag: string, username: string, password: string) => {
    const worker = workerName(tag);
    const bucket = `${worker}-data`;
    const { result } = await scripts.list(account);
    if (result.some(({ id }) => id === worker))
      throw new Error(`Worker ${worker} already exists.`);

    const cwd = join(import.meta.dirname, "..");
    const { durable_objects, ...config } = Bun.JSONC.parse(
      await readFile(join(cwd, "wrangler.jsonc"), "utf8"),
    ) as Pick<
      ScriptUpdateParams.Metadata,
      "compatibility_date" | "compatibility_flags" | "exports" | "observability"
    > & {
      durable_objects: { bindings: { name: string; class_name: string }[] };
    };

    const form = new FormData();
    form.set(
      "index.js",
      new Blob([await readFile(join(cwd, "dist/index.js"))], {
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
        main_module: "index.js",
        tags: [marker, `${tagPrefix}${tag}`],
        bindings: [
          ...durable_objects.bindings.map((binding) => ({
            ...binding,
            type: "durable_object_namespace" as const,
          })),
          { name: "BUCKET", type: "r2_bucket", bucket_name: bucket },
          { name: "USERNAME", type: "secret_text", text: username },
          { name: "PASSWORD", type: "secret_text", text: password },
        ],
      } satisfies ScriptUpdateParams.Metadata),
    );
    const { subdomain } = await cloudflare.workers.subdomains.get(account);
    await buckets.create({ ...account, name: bucket });
    await cloudflare.put(
      `/accounts/${account.account_id}/workers/scripts/${worker}`,
      { body: form },
    );
    await scripts.subdomain.create(worker, { ...account, enabled: true });
    console.log(`${tag}\thttps://${worker}.${subdomain}.workers.dev`);
  });

program
  .command("destroy <tag>")
  .description("Delete an instance and its stored data")
  .action(async (tag: string) => {
    const worker = workerName(tag);
    const bucket = `${worker}-data`;
    const { result } = await scripts.list({
      ...account,
      tags: `${marker}:yes`,
    });
    if (
      !result.some(
        ({ id, tags }) => id === worker && tags?.includes(`${tagPrefix}${tag}`),
      )
    )
      program.error(`No managed instance found for tag "${tag}".`);

    const { bindings } = await scripts.scriptAndVersionSettings.get(
      worker,
      account,
    );
    if (
      !bindings?.some(
        (binding) =>
          binding.type === "r2_bucket" &&
          binding.name === "BUCKET" &&
          binding.bucket_name === bucket,
      )
    )
      throw new Error(`Unexpected R2 binding for ${tag}`);

    await scripts.delete(worker, account);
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
      throw new Error(`R2 bucket cleanup failed for ${bucket}: ${job.status}`);
    await buckets.delete(bucket, account);
    console.log(`Destroyed ${tag}`);
  });

await program.parseAsync();
