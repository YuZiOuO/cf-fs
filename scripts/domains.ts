import Cloudflare from "cloudflare";
import { Command } from "commander";
import forge from "node-forge";
import { createHash } from "node:crypto";
import { writeFile } from "node:fs/promises";

type Context = {
  cloudflare: Cloudflare;
  account: { account_id: string };
};

const phase = "http_request_firewall_custom";
const hash = (value: string) =>
  createHash("sha256").update(value).digest("hex");
const certificateCommonName = (hostname: string) =>
  `cf-fs-host-${hash(hostname).slice(0, 24)}-client`;

async function findZone(
  command: Command,
  { cloudflare, account }: Context,
  hostname: string,
) {
  let match;
  for await (const zone of cloudflare.zones.list({
    account: { id: account.account_id },
    status: "active",
  })) {
    if (
      (hostname === zone.name || hostname.endsWith(`.${zone.name}`)) &&
      (!match || zone.name.length > match.name.length)
    )
      match = zone;
  }
  if (!match) command.error(`No active Cloudflare zone for ${hostname}.`);
  return { zone_id: match.id };
}

export const domains = {
  create(context: () => Context, workerName: (tag: string) => string) {
    const domain: Command = new Command("domain").description(
      "Manage custom domains and client certificates",
    );

    domain.commandsGroup("Domain bindings:");

    domain
      .command("attach <hostname> <tag>")
      .description(
        "Attach a custom domain to an instance and enable certificate access",
      )
      .action(async (requestedHostname: string, tag: string) => {
        const hostname = requestedHostname.toLowerCase();
        const { cloudflare, account } = context();
        const { domains } = cloudflare.workers;
        const service = workerName(tag);
        const {
          result: [bound],
        } = await domains.list({ ...account, hostname });
        const zone = bound
          ? { zone_id: bound.zone_id }
          : await findZone(domain, { cloudflare, account }, hostname);
        const {
          rulesets,
          certificateAuthorities: { hostnameAssociations },
        } = cloudflare;
        const hostnames =
          (await hostnameAssociations.get(zone)).hostnames ?? [];
        if (!hostnames.includes(hostname))
          await hostnameAssociations.update({
            ...zone,
            hostnames: [...hostnames, hostname],
          });

        const ref = `cf-fs-mtls-${hash(hostname).slice(0, 32)}`;
        const entry = await rulesets.phases
          .get(phase, zone)
          .catch((error: unknown) => {
            if (!(error instanceof Cloudflare.NotFoundError)) throw error;
          });
        const existing = entry?.rules.find((rule) => rule.ref === ref);
        const rule = {
          ref,
          description: `cf-fs client certificates for ${hostname}`,
          action: "block" as const,
          enabled: true,
          expression:
            `(http.host eq ${JSON.stringify(hostname)} and (` +
            "not cf.tls_client_auth.cert_verified or cf.tls_client_auth.cert_revoked or " +
            `cf.tls_client_auth.cert_subject_dn_rfc2253 ne "CN=${certificateCommonName(hostname)}"))`,
        };
        if (!entry) {
          await rulesets.create({
            ...zone,
            phase,
            kind: "zone",
            name: "Custom rules",
            rules: [rule],
          });
        } else if (!existing) {
          await rulesets.rules.create(entry.id, {
            ...zone,
            ...rule,
            position: { before: "" },
          });
        } else if (existing.expression !== rule.expression) {
          await rulesets.rules.edit(existing.id, {
            ...zone,
            ...rule,
            ruleset_id: entry.id,
          });
        }

        if (bound?.service !== service) {
          // Cloudflare requires this flag when replacing a Worker binding.
          const binding = {
            ...account,
            ...zone,
            hostname,
            service,
            ...(bound && { override_existing_origin: true }),
          };
          await domains.update(binding);
        }

        console.log(`TAG\tURL\n${tag}\thttps://${hostname}`);
      });

    domain
      .command("detach <hostname>")
      .description("Detach a custom domain from its instance")
      .action(async (requestedHostname: string) => {
        const hostname = requestedHostname.toLowerCase();
        const { cloudflare, account } = context();
        const { domains } = cloudflare.workers;
        const {
          result: [bound],
        } = await domains.list({ ...account, hostname });
        if (!bound) return;
        await domains.delete(bound.id, account);
        console.log(`Detached ${hostname}`);
      });

    domain.commandsGroup("Client certificates:");

    domain
      .command("sign <hostname>")
      .description("Issue a client certificate and save it as a .pfx file")
      .action(async (requestedHostname: string) => {
        const hostname = requestedHostname.toLowerCase();
        const { cloudflare, account } = context();
        const zone = await findZone(domain, { cloudflare, account }, hostname);
        const issuer = cloudflare.clientCertificates;

        const { publicKey, privateKey } = forge.pki.rsa.generateKeyPair(2048);
        const csr = forge.pki.createCertificationRequest();
        csr.publicKey = publicKey;
        csr.setSubject([
          { shortName: "CN", value: certificateCommonName(hostname) },
        ]);
        csr.sign(privateKey, forge.md.sha256.create());
        const certificate = await issuer.create({
          ...zone,
          csr: forge.pki.certificationRequestToPem(csr),
          validity_days: 365,
        });
        const certificateId = certificate.id!;
        const output = `${hostname}-${certificateId}.pfx`;
        try {
          const bundle = forge.pkcs12.toPkcs12Asn1(
            privateKey,
            forge.pki.certificateFromPem(certificate.certificate!),
            "",
            { friendlyName: hostname, algorithm: "3des" },
          );
          await writeFile(
            output,
            Buffer.from(forge.asn1.toDer(bundle).getBytes(), "latin1"),
            { flag: "wx", mode: 0o600 },
          );
        } catch (error) {
          await issuer
            .delete(certificateId, zone)
            .catch((revokeError: unknown) => {
              throw new AggregateError(
                [error, revokeError],
                `Could not finish issuing or revoke certificate ${certificateId}.`,
              );
            });
          throw error;
        }
        console.log(
          `URL\tPFX\tCERT_ID\nhttps://${hostname}\t${output}\t${certificateId}`,
        );
      });

    domain
      .command("certs <hostname>")
      .description("List active client certificates for a custom domain")
      .action(async (requestedHostname: string) => {
        const hostname = requestedHostname.toLowerCase();
        const { cloudflare, account } = context();
        const zone = await findZone(domain, { cloudflare, account }, hostname);
        const commonName = certificateCommonName(hostname);
        console.log("CERT_ID\tEXPIRES_ON");
        for await (const certificate of cloudflare.clientCertificates.list({
          ...zone,
          status: "active",
        })) {
          if (Date.parse(certificate.expires_on!) <= Date.now()) continue;
          if (certificate.common_name === commonName)
            console.log(`${certificate.id}\t${certificate.expires_on}`);
        }
      });

    domain
      .command("unsign <hostname> <cert-id>")
      .description("Revoke a client certificate issued for a custom domain")
      .action(async (requestedHostname: string, certificateId: string) => {
        const hostname = requestedHostname.toLowerCase();
        const { cloudflare, account } = context();
        const zone = await findZone(domain, { cloudflare, account }, hostname);
        const issuer = cloudflare.clientCertificates;
        const certificate = await issuer
          .get(certificateId, zone)
          .catch((error: unknown) => {
            if (
              error instanceof Cloudflare.BadRequestError &&
              error.errors.some(({ code }) => code === 1415)
            )
              domain.error(`Invalid certificate ID "${certificateId}".`);
            if (!(error instanceof Cloudflare.NotFoundError)) throw error;
          });
        if (
          certificate?.status !== "active" ||
          Date.parse(certificate.expires_on!) <= Date.now()
        )
          domain.error(
            `No active certificate "${certificateId}" for ${hostname}.`,
          );

        if (certificate.common_name !== certificateCommonName(hostname))
          domain.error(
            `Certificate "${certificateId}" does not belong to ${hostname}.`,
          );
        await issuer.delete(certificateId, zone);
        console.log(`Revoked certificate "${certificateId}" for ${hostname}`);
      });
    return domain;
  },
};
