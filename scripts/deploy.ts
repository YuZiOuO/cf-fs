#!/usr/bin/env bun

import Cloudflare from "cloudflare";
import type { ScriptUpdateParams } from "cloudflare/resources/workers/scripts";
import { CliAuthError, createCliAuth, fileLock, fileStorage } from "cli-auth";
import { Command } from "commander";
import forge from "node-forge";
import { createHash } from "node:crypto";
import { readFile, writeFile } from "node:fs/promises";
import { homedir } from "node:os";
import { join } from "node:path";
import { setTimeout } from "node:timers/promises";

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
  callbackPort: 8977,
  scope:
    "workers-scripts.admin workers-r2.write ssl-and-certificates.write zone-waf.write offline_access",
  storage: fileStorage({ dir: credentialsDir }).withLock(
    fileLock({ lockPath: join(credentialsDir, "credentials.lock") }),
  ),
});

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

program
  .command("list")
  .description("List managed instance tags and Worker URLs")
  .action(async () => {
    const { scripts } = cloudflare.workers;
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
    const { scripts } = cloudflare.workers;
    const { buckets } = cloudflare.r2;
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
  .command("sign <tag> <hostname>")
  .description("Issue a client certificate and save it as a .pfx file")
  .action(async (tag: string, requestedHostname: string) => {
    const worker = workerName(tag);
    const {
      result: [domain],
    } = await cloudflare.workers.domains.list({
      ...account,
      service: worker,
      hostname: requestedHostname,
    });
    if (!domain)
      program.error(`Attach "${requestedHostname}" to "${tag}" first.`);

    const issuer = cloudflare.clientCertificates;
    const { hostname } = domain;
    const zone = { zone_id: domain.zone_id };
    const { publicKey, privateKey } = forge.pki.rsa.generateKeyPair(2048);
    const csr = forge.pki.createCertificationRequest();
    csr.publicKey = publicKey;
    csr.setSubject([{ shortName: "CN", value: worker }]);
    csr.sign(privateKey, forge.md.sha256.create());
    const certificate = await issuer.create({
      ...zone,
      csr: forge.pki.certificationRequestToPem(csr),
      validity_days: 365,
    });
    const certificateId = certificate.id!;
    const output = `${worker}-${certificateId}.pfx`;
    try {
      const bundle = forge.pkcs12.toPkcs12Asn1(
        privateKey,
        forge.pki.certificateFromPem(certificate.certificate!),
        "",
        { friendlyName: hostname, algorithm: "3des" },
      );

      const { rulesets } = cloudflare;
      const phase = "http_request_firewall_custom";
      const ref = `cf-fs-mtls-${createHash("sha256").update(hostname).digest("hex").slice(0, 32)}`;
      const entry = await rulesets.phases
        .get(phase, zone)
        .catch((error: unknown) => {
          if (!(error instanceof Cloudflare.NotFoundError)) throw error;
        });
      const existing = entry?.rules.find((rule) => rule.ref === ref);
      const fingerprint = JSON.stringify(certificate.fingerprint_sha256!);

      const rule = {
        ref,
        description: `cf-fs client certificates for ${hostname}`,
        action: "block" as const,
        enabled: true,
        expression: existing
          ? existing.expression.replace("}", ` ${fingerprint}}`)
          : `(http.host eq ${JSON.stringify(hostname)} and (` +
            "not cf.tls_client_auth.cert_verified or cf.tls_client_auth.cert_revoked or " +
            `not cf.tls_client_auth.cert_fingerprint_sha256 in {${fingerprint}}))`,
      };
      if (!entry) {
        await rulesets.create({
          ...zone,
          phase,
          kind: "zone",
          name: "Custom rules",
          rules: [rule],
        });
      } else if (existing) {
        await rulesets.rules.edit(existing.id, {
          ...zone,
          ...rule,
          ruleset_id: entry.id,
        });
      } else {
        await rulesets.rules.create(entry.id, {
          ...zone,
          ...rule,
          position: { before: "" },
        });
      }

      const { hostnameAssociations } = cloudflare.certificateAuthorities;
      const hostnames = (await hostnameAssociations.get(zone)).hostnames ?? [];
      if (!hostnames.includes(hostname))
        await hostnameAssociations.update({
          ...zone,
          hostnames: [...hostnames, hostname],
        });
      await writeFile(
        output,
        Buffer.from(forge.asn1.toDer(bundle).getBytes(), "latin1"),
        { flag: "wx", mode: 0o600 },
      );
    } catch (error) {
      await issuer.delete(certificateId, zone).catch((revokeError: unknown) => {
        throw new AggregateError(
          [error, revokeError],
          `Could not finish issuing or revoke certificate ${certificateId}.`,
        );
      });
      throw error;
    }
    console.log(`https://${hostname}\t${output}\t${certificateId}`);
  });

program
  .command("destroy <tag>")
  .description("Delete an instance and its stored data")
  .action(async (tag: string) => {
    const { scripts } = cloudflare.workers;
    const { buckets } = cloudflare.r2;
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
