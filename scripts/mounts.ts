import Cloudflare from "cloudflare";
import { Command } from "commander";
import { hc } from "hono/client";
import { createHash } from "node:crypto";
import { readFile } from "node:fs/promises";
import { join } from "node:path";
import type { MountsAppType } from "../src/apps/mounts";

declare const Bun: { JSONC: { parse(text: string): unknown } };

type Context = {
  cloudflare: Cloudflare;
  account: { account_id: string };
};

async function resolveInstance(
  command: Command,
  { cloudflare, account }: Context,
  worker: string,
  tag: string,
) {
  const { bindings = [] } =
    await cloudflare.workers.scripts.scriptAndVersionSettings.get(
      worker,
      account,
    );
  const rootTokenBinding = bindings.find(
    (b) => b.type === "plain_text" && b.name === "ROOT_TOKEN",
  );
  if (
    !rootTokenBinding ||
    rootTokenBinding.type !== "plain_text" ||
    !rootTokenBinding.text
  )
    command.error(
      `Instance "${tag}" is missing ROOT_TOKEN. Run \`cf-fs deploy\` to update it.`,
    );
  const { subdomain } = await cloudflare.workers.subdomains.get(account);
  const client = hc<MountsAppType>(
    `https://${worker}.${subdomain}.workers.dev/__cf_fs/mounts`,
    {
      headers: { Authorization: `Bearer ${rootTokenBinding.text}` },
      fetch: async (input: RequestInfo | URL, init?: RequestInit) => {
        const res = await fetch(input, init);
        if (!res.ok)
          throw new Error(
            `Mount request failed (${res.status}): ${(await res.text()) || res.statusText}`,
          );
        return res;
      },
    },
  );
  return { client, bindings };
}

export const mounts = {
  create(context: () => Context, workerName: (tag: string) => string) {
    const mount: Command = new Command("mount").description(
      "Manage mounted storage backends",
    );

    mount
      .command("list <tag>")
      .description("List mounted storage backends for an instance")
      .action(async (tag: string) => {
        const ctx = context();
        const worker = workerName(tag);
        const { client, bindings } = await resolveInstance(
          mount,
          ctx,
          worker,
          tag,
        );
        const records = await (await client.index.$get()).json();
        if (records.length === 0) {
          console.log("No mounts configured.");
          return;
        }
        const r2Buckets = new Map(
          bindings.flatMap((b) =>
            b.type === "r2_bucket" ? [[b.name, b.bucket_name]] : [],
          ),
        );
        console.log("PATH\tTYPE\tTARGET");
        for (const { path, config } of records) {
          const target =
            config.type === "r2"
              ? (r2Buckets.get(config.binding) ?? config.binding)
              : `${config.endpoint}/${config.bucket}`;
          console.log(`${path}\t${config.type}\t${target}`);
        }
      });

    mount
      .command("r2 <tag> <path> [name]")
      .description(
        "Mount a managed R2 bucket (creates bucket and binding if needed)",
      )
      .action(async (tag: string, path: string, name: string = "default") => {
        const ctx = context();
        const { cloudflare, account } = ctx;
        const worker = workerName(tag);
        const bucket = `${worker}-${name}`;
        if (!/^[a-z0-9][a-z0-9-]*$/.test(name) || bucket.length > 63)
          mount.error(
            `Invalid R2 bucket name suffix "${name}" (use lowercase letters, digits, hyphens; max ${63 - worker.length - 1} chars).`,
          );

        const { client, bindings } = await resolveInstance(
          mount,
          ctx,
          worker,
          tag,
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

        if (
          !bindings.some((b) => b.type === "r2_bucket" && b.name === binding)
        ) {
          const { exports } = Bun.JSONC.parse(
            await readFile(
              join(import.meta.dirname, "..", "wrangler.jsonc"),
              "utf8",
            ),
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
          json: { path, config: { type: "r2", binding } },
        });
        console.log(
          `Mounted r2:${bucket} at ${path} (changes may take a few seconds to take effect)`,
        );
      });

    mount
      .command("s3 <tag> <path>")
      .description("Mount an S3-compatible bucket")
      .requiredOption("--endpoint <url>", "S3 endpoint URL")
      .requiredOption("--bucket <name>", "S3 bucket name")
      .requiredOption("--access-key-id <id>", "S3 access key ID")
      .requiredOption("--access-key-secret <secret>", "S3 access key secret")
      .option("--region <region>", "S3 region")
      .action(
        async (
          tag: string,
          path: string,
          options: {
            endpoint: string;
            bucket: string;
            accessKeyId: string;
            accessKeySecret: string;
            region?: string;
          },
        ) => {
          const ctx = context();
          const worker = workerName(tag);
          const { client } = await resolveInstance(mount, ctx, worker, tag);
          await client.index.$post({
            json: {
              path,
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
          console.log(
            `Mounted s3:${options.endpoint}/${options.bucket} at ${path}`,
          );
        },
      );

    mount
      .command("remove <tag> <path>")
      .description("Unmount a path (keeps bucket and SuperBlock data intact)")
      .action(async (tag: string, path: string) => {
        const ctx = context();
        const worker = workerName(tag);
        const { client } = await resolveInstance(mount, ctx, worker, tag);
        await client.index.$delete({ query: { path } });
        console.log(`Unmounted ${path}`);
      });

    return mount;
  },
};
