#!/usr/bin/env bun

import Cloudflare from "cloudflare";
import type { ScriptUpdateParams } from "cloudflare/resources/workers/scripts";
import { CliAuthError, createCliAuth, fileLock, fileStorage } from "cli-auth";
import { Command } from "commander";
import { createHash, randomBytes } from "node:crypto";
import { readFile } from "node:fs/promises";
import { homedir } from "node:os";
import { join } from "node:path";
import { setTimeout } from "node:timers/promises";
import { domains } from "./domains";
import { mounts } from "./mounts";

declare const Bun: { JSONC: { parse(text: string): unknown } };

let account: { account_id: string };
let cloudflare: Cloudflare;
const marker = "cf-fs-managed";
const tagPrefix = "cf-fs-instance:";
const workerName = (tag: string) =>
  `cf-fs-${createHash("sha256").update(tag).digest("hex").slice(0, 32)}`;

const clientId = "71ae241f48b639966dc6f9a4ebe832c4";
const program = new Command("cf-fs");
const credentialsDir = join(
  process.env.XDG_CONFIG_HOME || join(homedir(), ".config"),
  "cf-fs",
  createHash("sha256").update(clientId).digest("hex"),
);
const auth = createCliAuth({
  strategy: "authorization-code",
  clientId,
  provider: {
    metadata: {
      authorizationEndpoint: "https://dash.cloudflare.com/oauth2/auth",
      tokenEndpoint: "https://dash.cloudflare.com/oauth2/token",
      revocationEndpoint: "https://dash.cloudflare.com/oauth2/revoke",
    },
  },
  scope:
    "workers-scripts.admin workers-r2.write ssl-and-certificates.write offline_access",
  storage: fileStorage({ dir: credentialsDir }).withLock(
    fileLock({ lockPath: join(credentialsDir, "credentials.lock") }),
  ),
});

program.commandsGroup("Account:");

program
  .command("login")
  .description("Log in through Cloudflare OAuth")
  .action(async (_options, command: Command) => {
    await auth.login({
      onAuthorization: (url) =>
        console.log(`Open this URL in your browser:\n${url}`),
    });
    await connect(command);
    console.log("Logged in to Cloudflare.");
  });

program
  .command("logout")
  .description("Log out of Cloudflare")
  .action(async () => {
    await auth.logout();
    console.log("Logged out of Cloudflare.");
  });

async function connect(command: Command) {
  try {
    cloudflare = new Cloudflare({
      apiToken: await auth.getToken(),
      apiKey: null,
      apiEmail: null,
      userServiceKey: null,
      baseURL: "https://api.cloudflare.com/client/v4",
      maxRetries: 0,
    });
  } catch (error) {
    if (error instanceof CliAuthError && error.code === "token.refresh_failed")
      command.error("Run `cf-fs login` to authorize access to Cloudflare.");
    throw error;
  }
  const {
    result: [first, second],
  } = await cloudflare.accounts.list({ per_page: 2 });
  if (!first || second)
    command.error(
      "Could not determine your Cloudflare account. Run `cf-fs login` again.",
    );
  account = { account_id: first.id };
}

program.hook("preAction", async (_program, command) => {
  if (command.name() !== "login" && command.name() !== "logout")
    await connect(command);
});

program.commandsGroup("Instances:");

program
  .command("list")
  .description("List managed instances and their URLs and custom domains")
  .action(async () => {
    const { scripts, subdomains, domains } = cloudflare.workers;
    const { result } = await scripts.list({
      ...account,
      tags: `${marker}:yes`,
    });
    const instances = result.flatMap(({ id, tags }) => {
      const tag = tags
        ?.find((tag) => tag.startsWith(tagPrefix))
        ?.slice(tagPrefix.length);
      return tag && id === workerName(tag) ? [{ id, tag }] : [];
    });
    if (instances.length === 0) {
      console.log("No managed instances found.");
      return;
    }

    const [{ subdomain }, { result: bindings }] = await Promise.all([
      subdomains.get(account),
      domains.list(account),
    ]);
    const domainsByWorker = Map.groupBy(bindings, ({ service }) => service);
    console.log("TAG\tURL\tCUSTOM_DOMAINS");
    for (const { id, tag } of instances) {
      const hostnames = domainsByWorker
        .get(id)
        ?.map(({ hostname }) => hostname);
      console.log(
        `${tag}\thttps://${id}.${subdomain}.workers.dev\t${hostnames?.join(",") ?? ""}`,
      );
    }
  });

program
  .command("deploy <tag> <username> <password>")
  .description("Create or update an instance with the current CLI version")
  .action(async (tag: string, username: string, password: string) => {
    const { scripts } = cloudflare.workers;
    const worker = workerName(tag);
    const { result } = await scripts.list(account);
    const exists = result.some(({ id }) => id === worker);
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

    const cwd = join(import.meta.dirname, "..");
    const { durable_objects, ...config } = Bun.JSONC.parse(
      await readFile(join(cwd, "wrangler.jsonc"), "utf8"),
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
          { name: "USERNAME", type: "secret_text", text: username },
          { name: "PASSWORD", type: "secret_text", text: password },
        ],
      } satisfies ScriptUpdateParams.Metadata),
    );
    const { subdomain } = await cloudflare.workers.subdomains.get(account);
    await cloudflare.put(
      `/accounts/${account.account_id}/workers/scripts/${worker}`,
      { body: form },
    );
    await scripts.subdomain.create(worker, { ...account, enabled: true });
    console.log(`TAG\tURL\n${tag}\thttps://${worker}.${subdomain}.workers.dev`);
  });

program
  .command("destroy <tag>")
  .description("Delete an instance and its managed R2 data")
  .action(async (tag: string) => {
    const { scripts } = cloudflare.workers;
    const { buckets } = cloudflare.r2;
    const worker = workerName(tag);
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
        throw new Error(
          `R2 bucket cleanup failed for ${bucket}: ${job.status}`,
        );
      await buckets.delete(bucket, account);
    }
    console.log(`Destroyed ${tag}`);
  });

program.addCommand(
  mounts
    .create(() => ({ cloudflare, account }), workerName)
    .helpGroup("Mounts:"),
);

program.addCommand(
  domains
    .create(() => ({ cloudflare, account }), workerName)
    .helpGroup("Domains:"),
);

await program.parseAsync();
