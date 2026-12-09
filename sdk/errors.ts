export type CfFsErrorCode =
  | "instance_not_found"
  | "missing_root_token"
  | "invalid_bucket_name"
  | "zone_not_found"
  | "invalid_certificate"
  | "certificate_not_active"
  | "certificate_mismatch"
  | "mount_request_failed"
  | "cleanup_failed";

export class CfFsError extends Error {
  readonly code: CfFsErrorCode;

  constructor(
    code: CfFsErrorCode,
    message: string,
    options?: { cause?: unknown },
  ) {
    super(message, { cause: options?.cause });
    this.code = code;
  }
}
