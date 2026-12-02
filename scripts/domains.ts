import Cloudflare from "cloudflare";
import type { Command } from "commander";
import forge from "node-forge";
import { createHash } from "node:crypto";
import { writeFile } from "node:fs/promises";

type Context = {
  cloudflare: Cloudflare;
  account: { account_id: string };
};
type Zone = { zone_id: string };

const phase = "http_request_firewall_custom";
const certificatePrefix = "cf-fs-host-";
const certificateHashLength = 24;
const subjectField = "cf.tls_client_auth.cert_subject_dn_rfc2253";
const legacyFingerprintSet =
  /cf\.tls_client_auth\.cert_fingerprint_sha256 in (\{[^}]+\})/;
const hash = (value: string) =>
  createHash("sha256").update(value).digest("hex");

async function findZone(
  { cloudflare, account }: Context,
  hostname: string,
): Promise<Zone> {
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
  if (!match) throw new Error(`No active Cloudflare zone for ${hostname}.`);
  return { zone_id: match.id };
}

async function findRule(cloudflare: Cloudflare, zone: Zone, hostname: string) {
  const ref = `cf-fs-mtls-${hash(hostname).slice(0, 32)}`;
  const entry = await cloudflare.rulesets.phases
    .get(phase, zone)
    .catch((error: unknown) => {
      if (!(error instanceof Cloudflare.NotFoundError)) throw error;
    });
  return {
    ref,
    entry,
    existing: entry?.rules.find((rule) => rule.ref === ref),
  };
}

export function registerDomainCommands(
  program: Command,
  context: () => Context,
  workerName: (tag: string) => string,
) {
  const domain = program
    .command("domain")
    .description("Manage custom domains and client certificates");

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
        : await findZone({ cloudflare, account }, hostname);
      const {
        rulesets,
        certificateAuthorities: { hostnameAssociations },
      } = cloudflare;
      const hostnames = (await hostnameAssociations.get(zone)).hostnames ?? [];
      if (!hostnames.includes(hostname))
        await hostnameAssociations.update({
          ...zone,
          hostnames: [...hostnames, hostname],
        });

      const { ref, entry, existing } = await findRule(
        cloudflare,
        zone,
        hostname,
      );
      const legacy = existing?.expression.match(legacyFingerprintSet)?.[1];
      const prefix = `${certificatePrefix}${hash(hostname).slice(0, certificateHashLength)}-`;
      const rejectedSubject = `not starts_with(${subjectField}, "CN=${prefix}")`;
      const unauthorized = legacy
        ? `(${rejectedSubject} and not cf.tls_client_auth.cert_fingerprint_sha256 in ${legacy})`
        : rejectedSubject;
      const rule = {
        ref,
        description: `cf-fs client certificates for ${hostname}`,
        action: "block" as const,
        enabled: true,
        expression:
          `(http.host eq ${JSON.stringify(hostname)} and (` +
          "not cf.tls_client_auth.cert_verified or cf.tls_client_auth.cert_revoked or " +
          `${unauthorized}))`,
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
    .command("sign <hostname> <cert-tag>")
    .description("Issue a client certificate and save it as a .pfx file")
    .action(async (requestedHostname: string, tag: string) => {
      const hostname = requestedHostname.toLowerCase();
      const { cloudflare, account } = context();
      const zone = await findZone({ cloudflare, account }, hostname);
      const { existing } = await findRule(cloudflare, zone, hostname);
      const prefix = `${certificatePrefix}${hash(hostname).slice(0, certificateHashLength)}-`;
      if (!existing?.expression.includes(`"CN=${prefix}"`))
        program.error(
          `Run \`cf-fs domain attach ${hostname} <tag>\` to configure certificate access first.`,
        );
      const issuer = cloudflare.clientCertificates;
      const cn = `${prefix}${hash(tag).slice(0, certificateHashLength)}`;
      for await (const certificate of issuer.list({
        ...zone,
        status: "active",
      })) {
        if (
          certificate.common_name === cn &&
          Date.parse(certificate.expires_on!) > Date.now()
        )
          program.error(`Certificate "${tag}" already exists for ${hostname}.`);
      }

      const { publicKey, privateKey } = forge.pki.rsa.generateKeyPair(2048);
      const csr = forge.pki.createCertificationRequest();
      csr.publicKey = publicKey;
      csr.setSubject([
        { shortName: "OU", value: tag },
        { shortName: "CN", value: cn },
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
      const zone = await findZone({ cloudflare, account }, hostname);
      const { existing } = await findRule(cloudflare, zone, hostname);
      const legacy = existing?.expression.match(legacyFingerprintSet)?.[1];
      const prefix = `${certificatePrefix}${hash(hostname).slice(0, certificateHashLength)}-`;
      console.log("CERT_TAG\tCERT_ID\tEXPIRES_ON");
      for await (const certificate of cloudflare.clientCertificates.list({
        ...zone,
        status: "active",
      })) {
        if (Date.parse(certificate.expires_on!) <= Date.now()) continue;
        const { id, common_name, organizational_unit, fingerprint_sha256 } =
          certificate;
        const matchesPrefix = common_name?.startsWith(prefix);
        if (
          matchesPrefix ||
          legacy?.includes(JSON.stringify(fingerprint_sha256))
        ) {
          const tag = (matchesPrefix && organizational_unit) || id;
          console.log(`${tag}\t${id}\t${certificate.expires_on}`);
        }
      }
    });

  domain
    .command("unsign <hostname> <cert-tag>")
    .description("Revoke a client certificate issued for a custom domain")
    .action(async (requestedHostname: string, tag: string) => {
      const hostname = requestedHostname.toLowerCase();
      const { cloudflare, account } = context();
      const zone = await findZone({ cloudflare, account }, hostname);
      const issuer = cloudflare.clientCertificates;
      const prefix = `${certificatePrefix}${hash(hostname).slice(0, certificateHashLength)}-`;
      const cn = `${prefix}${hash(tag).slice(0, certificateHashLength)}`;
      for await (const certificate of issuer.list({
        ...zone,
        status: "active",
      })) {
        if (Date.parse(certificate.expires_on!) <= Date.now()) continue;
        if (
          certificate.common_name !== cn &&
          !(
            certificate.id === tag &&
            certificate.common_name?.startsWith(prefix)
          )
        ) {
          if (certificate.id !== tag) continue;
          const { existing } = await findRule(cloudflare, zone, hostname);
          const legacy = existing?.expression.match(legacyFingerprintSet)?.[1];
          if (!legacy?.includes(JSON.stringify(certificate.fingerprint_sha256)))
            continue;
        }
        await issuer.delete(certificate.id!, zone);
        console.log(`Revoked certificate "${tag}" for ${hostname}`);
        return;
      }
      program.error(`No active certificate "${tag}" for ${hostname}.`);
    });
}
