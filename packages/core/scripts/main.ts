#!/usr/bin/env bun

import { onError, ORPCError, os } from "@orpc/server";
import { CliAuthError, createCliAuth, fileLock, fileStorage } from "cli-auth";
import Cloudflare from "cloudflare";
import { Command } from "commander";
import { createHash, randomBytes } from "node:crypto";
import { unlink, writeFile } from "node:fs/promises";
import { homedir } from "node:os";
import { join } from "node:path";
import { createInterface } from "node:readline/promises";
import { z } from "zod";
import pkg from "../package.json" with { type: "json" };
import { CfFs } from "../sdk";
import { domains } from "../sdk/domains";
import { instances } from "../sdk/instances";
import { shell } from "../sdk/shell";
import { procedure } from "../sdk/context";

const clientId = "71ae241f48b639966dc6f9a4ebe832c4";
const credentialsDir = join(
  process.env.XDG_CONFIG_HOME || join(homedir(), ".config"),
  "cf-fs",
  createHash("sha256").update(clientId).digest("hex"),
);
const accountFile = join(credentialsDir, "account.json");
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

const program = new Command("cf-fs").version(pkg.version);
let client: CfFs | undefined;

program.commandsGroup("Account:");

program
  .command("login")
  .description("Log in through Cloudflare OAuth")
  .action(async () => {
    await auth.login({
      onAuthorization: (url) =>
        console.log(`Open this URL in your browser:\n${url}`),
    });
    const cloudflare = new Cloudflare({
      apiToken: await auth.getToken(),
      apiKey: null,
      apiEmail: null,
      userServiceKey: null,
      baseURL: "https://api.cloudflare.com/client/v4",
      maxRetries: 0,
    });
    const accounts = await Array.fromAsync(cloudflare.accounts.list());
    if (accounts.length === 0)
      throw new Error("The authorized user has no Cloudflare accounts.");
    let index = 0;
    if (accounts.length > 1) {
      const terminal = createInterface({
        input: process.stdin,
        output: process.stdout,
      });
      console.log("Select a Cloudflare account:");
      for (const [i, { name, id }] of accounts.entries())
        console.log(`  ${i + 1}) ${name} (${id})`);
      index =
        Number(await terminal.question(`Account [1-${accounts.length}]: `)) - 1;
      terminal.close();
      if (!(index in accounts)) throw new Error("Invalid account selection.");
    }
    const { id, name } = accounts[index];
    await writeFile(accountFile, JSON.stringify({ id, name }), { mode: 0o600 });
    console.log("Logged in to Cloudflare.");
  });

program
  .command("logout")
  .description("Log out of Cloudflare")
  .action(async () => {
    await auth.logout();
    await unlink(accountFile).catch((error: NodeJS.ErrnoException) => {
      if (error.code !== "ENOENT") throw error;
    });
    console.log("Logged out of Cloudflare.");
  });

program.hook("preAction", (_program, command) => {
  if (
    command.name() === "login" ||
    command.name() === "logout" ||
    command.name() === "rpc"
  )
    return;
  client = new CfFs({
    auth: async () => {
      let token: string;
      try {
        token = await auth.getToken();
      } catch (error) {
        if (
          error instanceof CliAuthError &&
          error.code === "token.refresh_failed"
        )
          command.error("Run `cf-fs login` to authorize access to Cloudflare.");
        throw error;
      }
      const account = (await Bun.file(accountFile)
        .json()
        .catch(() => null)) as { id: string; name: string } | null;
      if (!account)
        throw new Error("No account selected. Run `cf-fs login` again.");
      return { accountId: account.id, token };
    },
  });
});

program.commandsGroup("Instances:");

program
  .command("list")
  .description("List managed instances and their URLs and custom domains")
  .action(async () => {
    const instances = await client!.instances.list();
    if (instances.length === 0) {
      console.log("No managed instances found.");
      return;
    }
    console.log("TAG\tVERSION\tURL\tCUSTOM_DOMAINS");
    for (const { tag, version, url, customDomains } of instances) {
      console.log(`${tag}\t${version}\t${url}\t${customDomains.join(",")}`);
    }
  });

program
  .command("deploy <tag> [username] [password]")
  .description(
    "Create or update an instance; username and password are optional",
  )
  .action(async (tag: string, username?: string, password?: string) => {
    const { url } = await client!.instances.deploy({
      tag,
      basicAuth:
        username || password
          ? { username: username ?? "", password: password ?? "" }
          : undefined,
    });
    console.log(`TAG\tURL\n${tag}\t${url}`);
  });

program
  .command("destroy <tag>")
  .description("Delete an instance and its managed R2 data")
  .action(async (tag: string) => {
    await client!.instances.destroy({ tag });
    console.log(`Destroyed ${tag}`);
  });

const mount = program
  .command("mount")
  .description("Manage mounted storage backends");

mount.commandsGroup("Mounts:");

mount
  .command("list <tag>")
  .description("List mounted storage backends for an instance")
  .action(async (tag: string) => {
    const records = await client!.shell.findmnt({ tag });
    if (records.length === 0) {
      console.log("No mounts configured.");
      return;
    }
    console.log("PATH\tTYPE\tTARGET");
    for (const record of records) {
      let target: string;
      switch (record.type) {
        case "r2":
          target = record.bucket;
          break;
        case "s3":
          target = `${record.endpoint}/${record.bucket}`;
          break;
        case "azure":
          target = record.container;
          break;
      }
      console.log(`${record.path}\t${record.type}\t${target}`);
    }
  });

mount
  .command("r2 <tag> <path> [name]")
  .description(
    "Mount a managed R2 bucket (creates bucket and binding if needed)",
  )
  .action(async (tag: string, path: string, name: string = "default") => {
    const result = await client!.shell.mount({
      tag,
      path,
      type: "r2",
      name,
    });
    if (result.type === "r2")
      console.log(
        `Mounted r2:${result.bucket} at ${path} (changes may take a few seconds to take effect)`,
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
      await client!.shell.mount({ tag, path, type: "s3", ...options });
      console.log(
        `Mounted s3:${options.endpoint}/${options.bucket} at ${path}`,
      );
    },
  );

mount
  .command("azure <tag> <path>")
  .description("Mount an Azure Blob Storage container")
  .requiredOption(
    "--connection-string <string>",
    "Azure Storage connection string",
  )
  .requiredOption("--container <name>", "Azure Blob Storage container name")
  .action(
    async (
      tag: string,
      path: string,
      options: {
        connectionString: string;
        container: string;
      },
    ) => {
      await client!.shell.mount({ tag, path, type: "azure", ...options });
      console.log(`Mounted azure:${options.container} at ${path}`);
    },
  );

mount
  .command("remove <tag> <path>")
  .description("Unmount a path (keeps bucket and SuperBlock data intact)")
  .action(async (tag: string, path: string) => {
    await client!.shell.umount({ tag, path });
    console.log(`Unmounted ${path}`);
  });

const domain = program
  .command("domain")
  .description("Manage custom domains and client certificates");

domain.commandsGroup("Domain bindings:");

domain
  .command("attach <hostname> <tag>")
  .description(
    "Attach a custom domain to an instance and enable certificate access",
  )
  .action(async (hostname: string, tag: string) => {
    const { url } = await client!.domains.attach({ tag, hostname });
    console.log(`TAG\tURL\n${tag}\t${url}`);
  });

domain
  .command("detach <hostname>")
  .description("Detach a custom domain from its instance")
  .action(async (hostname: string) => {
    await client!.domains.detach({ hostname });
    console.log(`Detached ${hostname.toLowerCase()}`);
  });

domain.commandsGroup("Client certificates:");

domain
  .command("sign <hostname>")
  .description("Issue a client certificate and save it as a .pfx file")
  .action(async (hostname: string) => {
    const { certificateId, pfxBase64 } = await client!.domains.issueCertificate(
      {
        hostname,
      },
    );
    const output = `${hostname.toLowerCase()}-${certificateId}.pfx`;
    try {
      await writeFile(output, Buffer.from(pfxBase64, "base64"), {
        flag: "wx",
        mode: 0o600,
      });
    } catch (error) {
      await client!.domains
        .revokeCertificate({ hostname, certificateId })
        .catch((revokeError: unknown) => {
          throw new AggregateError(
            [error, revokeError],
            `Could not finish issuing or revoke certificate ${certificateId}.`,
          );
        });
      throw error;
    }
    console.log(`PFX\tCERT_ID\n${output}\t${certificateId}`);
  });

domain
  .command("certs <hostname>")
  .description("List active client certificates for a custom domain")
  .action(async (hostname: string) => {
    console.log("CERT_ID\tEXPIRES_ON");
    for (const { id, expiresOn } of await client!.domains.listCertificates({
      hostname,
    }))
      console.log(`${id}\t${expiresOn}`);
  });

domain
  .command("unsign <hostname> <cert-id>")
  .description("Revoke a client certificate issued for a custom domain")
  .action(async (hostname: string, certificateId: string) => {
    await client!.domains.revokeCertificate({ hostname, certificateId });
    console.log(
      `Revoked certificate "${certificateId}" for ${hostname.toLowerCase()}`,
    );
  });

program
  .command("rpc", { hidden: true })
  .description("Start the local OpenAPI server")
  .option("--schema", "Print the OpenAPI contract and exit")
  .action(async ({ schema }: { schema?: boolean }) => {
    const rpcClient = new CfFs({
      auth: async () => {
        const token = await auth.getToken();
        const account = (await Bun.file(accountFile)
          .json()
          .catch(() => null)) as { id: string; name: string } | null;
        if (!account)
          throw new ORPCError("UNAUTHORIZED", {
            defined: true,
            message: "No Cloudflare account selected.",
          });
        return { token, accountId: account.id };
      },
    });
    const router = {
      auth: {
        status: os
          .input(z.void())
          .output(
            z.object({
              authenticated: z.boolean(),
              account: z
                .object({ id: z.string().min(1), name: z.string() })
                .nullable(),
            }),
          )
          .handler(async () => {
            try {
              await auth.getToken();
              const account = (await Bun.file(accountFile)
                .json()
                .catch(() => null)) as { id: string; name: string } | null;
              return { authenticated: true, account };
            } catch {
              return { authenticated: false, account: null };
            }
          }),
        accounts: procedure
          .input(z.void())
          .output(
            z.array(z.object({ id: z.string().min(1), name: z.string() })),
          )
          .handler(async () => {
            const cloudflare = new Cloudflare({
              apiToken: await auth.getToken(),
              apiKey: null,
              apiEmail: null,
              userServiceKey: null,
              baseURL: "https://api.cloudflare.com/client/v4",
              maxRetries: 0,
            });
            const list = await Array.fromAsync(cloudflare.accounts.list());
            return list.map(({ id, name }) => ({ id, name }));
          }),
        login: os
          .errors({ UNAUTHORIZED: {} })
          .input(z.void())
          .output(z.object({ url: z.string().nullable() }))
          .handler(() => {
            const { promise, resolve, reject } = Promise.withResolvers<{
              url: string | null;
            }>();
            void auth
              .login({
                onAuthorization: (url) =>
                  resolve(
                    unlink(accountFile)
                      .catch(() => {})
                      .then(() => {
                        rpcClient.context.clearInstanceCache();
                        return { url };
                      }),
                  ),
              })
              .then(
                () => resolve({ url: null }),
                (err) => {
                  console.error(err);
                  reject(err);
                },
              );
            return promise;
          }),
        selectAccount: os
          .input(z.object({ id: z.string().min(1), name: z.string() }))
          .output(z.void())
          .handler(async ({ input }) => {
            await writeFile(accountFile, JSON.stringify(input), {
              mode: 0o600,
            });
            rpcClient.context.clearInstanceCache();
          }),
        logout: os
          .input(z.void())
          .output(z.void())
          .handler(async () => {
            await auth.logout();
            await unlink(accountFile).catch(() => {});
            rpcClient.context.clearInstanceCache();
          }),
      },
      instances,
      domains,
      shell,
    };

    if (schema) {
      const [{ OpenAPIGenerator }, { ZodToJsonSchemaConverter }] =
        await Promise.all([import("@orpc/openapi"), import("@orpc/zod/zod4")]);
      const spec = await new OpenAPIGenerator({
        schemaConverters: [new ZodToJsonSchemaConverter()],
      }).generate(router, {
        info: { title: "cf-fs RPC", version: "1.0.0" },
        components: {
          securitySchemes: { bearerAuth: { type: "http", scheme: "bearer" } },
        },
        security: [{ bearerAuth: [] }],
      });
      console.log(JSON.stringify(spec, null, 2));
      return;
    }

    const { OpenAPIHandler } = await import("@orpc/openapi/fetch");
    const token = randomBytes(32).toString("hex");
    const handler = new OpenAPIHandler(router, {
      clientInterceptors: [
        onError((err) => {
          if (err instanceof CliAuthError)
            throw new ORPCError("UNAUTHORIZED", {
              defined: true,
              message: err.message,
              cause: err,
            });
          if (!(err instanceof ORPCError))
            throw new ORPCError("INTERNAL_SERVER_ERROR", {
              message: Error.isError(err) ? err.message : String(err),
              cause: err,
            });
        }),
      ],
    });
    const server = Bun.serve({
      hostname: "127.0.0.1",
      port: 0,
      idleTimeout: 255,
      maxRequestBodySize: Number.MAX_SAFE_INTEGER,
      async fetch(request) {
        if (request.headers.get("Authorization") !== `Bearer ${token}`)
          return new Response("Unauthorized", { status: 401 });
        const { matched, response } = await handler.handle(request, {
          context: rpcClient.context,
        });
        return matched ? response : new Response("Not found", { status: 404 });
      },
    });
    process.stdout.write(
      `${JSON.stringify({ url: `http://127.0.0.1:${server.port}`, token, version: pkg.version })}\n`,
    );
    try {
      await Bun.stdin.stream().pipeTo(new WritableStream());
    } finally {
      await server.stop(true);
      process.exit(0);
    }
  });

await program.parseAsync();
