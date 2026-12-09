import { BadRequestError, NotFoundError } from "cloudflare";
import type Cloudflare from "cloudflare";
import forge from "node-forge";
import { createHash } from "node:crypto";
import type { Context } from "./context";
import { CfFsError } from "./errors";
import type { Certificate, DomainOperations } from "./types";

export class Domains implements DomainOperations {
  constructor(private readonly ctx: Context) {}

  async attach({
    tag,
    hostname: requestedHostname,
  }: {
    tag: string;
    hostname: string;
  }): Promise<{ url: string }> {
    const hostname = requestedHostname.toLowerCase();
    const { cloudflare, account } = await this.ctx.cf();
    const { domains } = cloudflare.workers;
    const service = this.ctx.util().workerName(tag);
    const {
      result: [bound],
    } = await domains.list({ ...account, hostname });
    const zone = bound
      ? { zone_id: bound.zone_id }
      : await this.findZone(hostname, { cloudflare, account });
    const {
      certificateAuthorities: { hostnameAssociations },
    } = cloudflare;
    const hostnames = (await hostnameAssociations.get(zone)).hostnames ?? [];
    if (!hostnames.includes(hostname))
      await hostnameAssociations.update({
        ...zone,
        hostnames: [...hostnames, hostname],
      });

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
    return { url: `https://${hostname}` };
  }

  async detach({
    hostname: requestedHostname,
  }: {
    hostname: string;
  }): Promise<void> {
    const hostname = requestedHostname.toLowerCase();
    const { cloudflare, account } = await this.ctx.cf();
    const {
      result: [bound],
    } = await cloudflare.workers.domains.list({ ...account, hostname });
    if (!bound) return;
    await cloudflare.workers.domains.delete(bound.id, account);
  }

  async issueCertificate({
    hostname: requestedHostname,
  }: {
    hostname: string;
  }): Promise<{ certificateId: string; pfx: Uint8Array }> {
    const hostname = requestedHostname.toLowerCase();
    const { cloudflare, account } = await this.ctx.cf();
    const zone = await this.findZone(hostname, { cloudflare, account });
    const issuer = cloudflare.clientCertificates;

    const { publicKey, privateKey } = forge.pki.rsa.generateKeyPair(2048);
    const csr = forge.pki.createCertificationRequest();
    csr.publicKey = publicKey;
    csr.setSubject([
      {
        shortName: "CN",
        value: this.clientCommonName(hostname),
      },
    ]);
    csr.sign(privateKey, forge.md.sha256.create());
    const certificate = await issuer.create({
      ...zone,
      csr: forge.pki.certificationRequestToPem(csr),
      validity_days: 365,
    });
    const certificateId = certificate.id!;
    const bundle = forge.pkcs12.toPkcs12Asn1(
      privateKey,
      forge.pki.certificateFromPem(certificate.certificate!),
      "",
      { friendlyName: hostname, algorithm: "3des" },
    );
    return {
      certificateId,
      pfx: Buffer.from(
        forge.asn1.toDer(bundle).getBytes(),
        "latin1",
      ) as unknown as Uint8Array,
    };
  }

  async listCertificates({
    hostname: requestedHostname,
  }: {
    hostname: string;
  }): Promise<Certificate[]> {
    const hostname = requestedHostname.toLowerCase();
    const { cloudflare, account } = await this.ctx.cf();
    const zone = await this.findZone(hostname, { cloudflare, account });
    const commonName = this.clientCommonName(hostname);
    const certificates: Certificate[] = [];
    for await (const certificate of cloudflare.clientCertificates.list({
      ...zone,
      status: "active",
    })) {
      if (Date.parse(certificate.expires_on!) <= Date.now()) continue;
      if (certificate.common_name === commonName)
        certificates.push({
          id: certificate.id!,
          expiresOn: certificate.expires_on!,
        });
    }
    return certificates;
  }

  async revokeCertificate({
    hostname: requestedHostname,
    certificateId,
  }: {
    hostname: string;
    certificateId: string;
  }): Promise<void> {
    const hostname = requestedHostname.toLowerCase();
    const { cloudflare, account } = await this.ctx.cf();
    const zone = await this.findZone(hostname, { cloudflare, account });
    const issuer = cloudflare.clientCertificates;
    const certificate = await issuer
      .get(certificateId, zone)
      .catch((error: unknown) => {
        if (
          error instanceof BadRequestError &&
          error.errors.some(({ code }) => code === 1415)
        )
          throw new CfFsError(
            "invalid_certificate",
            `Invalid certificate ID "${certificateId}".`,
          );
        if (!(error instanceof NotFoundError)) throw error;
      });
    if (
      !certificate ||
      certificate.status !== "active" ||
      Date.parse(certificate.expires_on!) <= Date.now()
    )
      throw new CfFsError(
        "certificate_not_active",
        `No active certificate "${certificateId}" for ${hostname}.`,
      );

    if (certificate.common_name !== this.clientCommonName(hostname))
      throw new CfFsError(
        "certificate_mismatch",
        `Certificate "${certificateId}" does not belong to ${hostname}.`,
      );
    await issuer.delete(certificateId, zone);
  }

  private async findZone(
    hostname: string,
    {
      cloudflare,
      account,
    }: { cloudflare: Cloudflare; account: { account_id: string } },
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
    if (!match)
      throw new CfFsError(
        "zone_not_found",
        `No active Cloudflare zone for ${hostname}.`,
      );
    return { zone_id: match.id };
  }

  private clientCommonName(hostname: string): string {
    return `cf-fs-host-${createHash("sha256").update(hostname).digest("hex").slice(0, 24)}-client`;
  }
}
