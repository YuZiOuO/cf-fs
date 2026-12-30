import { BadRequestError, NotFoundError } from "cloudflare";
import { Buffer } from "node:buffer";
import { createHash } from "node:crypto";
import forge from "node-forge";
import { z } from "zod";
import { procedure, workerName, type Context } from "./context";

const hostnameSchema = z.object({ hostname: z.string().min(1) });
const certificateSchema = z.object({ id: z.string(), expiresOn: z.string() });

function clientCommonName(hostname: string) {
  return `cf-fs-host-${createHash("sha256").update(hostname).digest("hex").slice(0, 24)}-client`;
}

async function findZone(
  hostname: string,
  { cloudflare, account }: Awaited<ReturnType<Context["cf"]>>,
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
  return match ? { zone_id: match.id } : undefined;
}

export const domains = {
  attach: procedure
    .errors({ ZONE_NOT_FOUND: { status: 404 } })
    .input(hostnameSchema.extend({ tag: z.string().min(1) }))
    .output(z.object({ url: z.string() }))
    .handler(async ({ context, input, errors }) => {
      const hostname = input.hostname.toLowerCase();
      const { cloudflare, account } = await context.cf();
      const { domains } = cloudflare.workers;
      const service = workerName(input.tag);
      const {
        result: [bound],
      } = await domains.list({ ...account, hostname });
      const zone = bound
        ? { zone_id: bound.zone_id }
        : await findZone(hostname, { cloudflare, account });
      if (!zone)
        throw errors.ZONE_NOT_FOUND({
          message: `No active Cloudflare zone for ${hostname}.`,
        });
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
        await domains.update({
          ...account,
          ...zone,
          hostname,
          service,
          ...(bound && { override_existing_origin: true }),
        });
        context.clearInstanceCache(bound ? undefined : input.tag);
      }
      return { url: `https://${hostname}` };
    }),

  detach: procedure
    .input(hostnameSchema)
    .output(z.void())
    .handler(async ({ context, input }) => {
      const hostname = input.hostname.toLowerCase();
      const { cloudflare, account } = await context.cf();
      const {
        result: [bound],
      } = await cloudflare.workers.domains.list({
        ...account,
        hostname,
      });
      if (!bound) return;
      await cloudflare.workers.domains.delete(bound.id, account);
      context.clearInstanceCache();
    }),

  issueCertificate: procedure
    .errors({ ZONE_NOT_FOUND: { status: 404 } })
    .input(hostnameSchema)
    .output(z.object({ certificateId: z.string(), pfxBase64: z.string() }))
    .handler(async ({ context, input, errors }) => {
      const hostname = input.hostname.toLowerCase();
      const cf = await context.cf();
      const zone = await findZone(hostname, cf);
      if (!zone)
        throw errors.ZONE_NOT_FOUND({
          message: `No active Cloudflare zone for ${hostname}.`,
        });
      const issuer = cf.cloudflare.clientCertificates;

      const { publicKey, privateKey } = forge.pki.rsa.generateKeyPair(2048);
      const csr = forge.pki.createCertificationRequest();
      csr.publicKey = publicKey;
      csr.setSubject([{ shortName: "CN", value: clientCommonName(hostname) }]);
      csr.sign(privateKey, forge.md.sha256.create());
      const certificate = await issuer.create({
        ...zone,
        csr: forge.pki.certificationRequestToPem(csr),
        validity_days: 365,
      });
      const bundle = forge.pkcs12.toPkcs12Asn1(
        privateKey,
        forge.pki.certificateFromPem(certificate.certificate!),
        "",
        { friendlyName: hostname, algorithm: "3des" },
      );
      return {
        certificateId: certificate.id!,
        pfxBase64: Buffer.from(
          forge.asn1.toDer(bundle).getBytes(),
          "latin1",
        ).toString("base64"),
      };
    }),

  listCertificates: procedure
    .errors({ ZONE_NOT_FOUND: { status: 404 } })
    .input(hostnameSchema)
    .output(z.array(certificateSchema))
    .handler(async ({ context, input, errors }) => {
      const hostname = input.hostname.toLowerCase();
      const cf = await context.cf();
      const zone = await findZone(hostname, cf);
      if (!zone)
        throw errors.ZONE_NOT_FOUND({
          message: `No active Cloudflare zone for ${hostname}.`,
        });
      const commonName = clientCommonName(hostname);
      const certificates: z.infer<typeof certificateSchema>[] = [];
      for await (const certificate of cf.cloudflare.clientCertificates.list({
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
    }),

  revokeCertificate: procedure
    .errors({
      ZONE_NOT_FOUND: { status: 404 },
      INVALID_CERT_ID: { status: 400 },
      CERT_NOT_FOUND: { status: 404 },
      CERT_HOST_MISMATCH: { status: 400 },
    })
    .input(
      hostnameSchema.extend({
        certificateId: z.string().min(1),
      }),
    )
    .output(z.void())
    .handler(async ({ context, input, errors }) => {
      const hostname = input.hostname.toLowerCase();
      const cf = await context.cf();
      const zone = await findZone(hostname, cf);
      if (!zone)
        throw errors.ZONE_NOT_FOUND({
          message: `No active Cloudflare zone for ${hostname}.`,
        });
      const issuer = cf.cloudflare.clientCertificates;
      const certificate = await issuer
        .get(input.certificateId, zone)
        .catch((error: unknown) => {
          if (
            error instanceof BadRequestError &&
            error.errors.some(({ code }) => code === 1415)
          )
            throw errors.INVALID_CERT_ID({
              message: `Invalid certificate ID "${input.certificateId}".`,
            });
          if (!(error instanceof NotFoundError)) throw error;
        });
      if (
        !certificate ||
        certificate.status !== "active" ||
        Date.parse(certificate.expires_on!) <= Date.now()
      )
        throw errors.CERT_NOT_FOUND({
          message: `No active certificate "${input.certificateId}" for ${hostname}.`,
        });
      if (certificate.common_name !== clientCommonName(hostname))
        throw errors.CERT_HOST_MISMATCH({
          message: `Certificate "${input.certificateId}" does not belong to ${hostname}.`,
        });
      await issuer.delete(input.certificateId, zone);
    }),
};
