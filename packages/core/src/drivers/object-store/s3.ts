import {
  AbortMultipartUploadCommand,
  CompleteMultipartUploadCommand,
  CreateMultipartUploadCommand,
  DeleteObjectsCommand,
  GetObjectCommand,
  HeadObjectCommand,
  PutObjectCommand,
  S3Client,
  S3ServiceException,
  UploadPartCommand,
} from "@aws-sdk/client-s3";
import { FetchHttpHandler } from "@smithy/fetch-http-handler";
import { InvalidConfigError } from "../errors";
import type { ObjectStore } from "./interface";

const isNotFound = (err: unknown) =>
  (err instanceof S3ServiceException && err.$metadata.httpStatusCode === 404) ||
  (Error.isError(err) && ["NoSuchKey", "NotFound"].includes(err.name));

export interface S3Config {
  type: "s3";
  endpoint: string;
  bucket: string;
  accessKeyId: string;
  accessKeySecret: string;
  region?: string;
}

export class S3ObjectStore implements ObjectStore {
  readonly id;
  private readonly client;
  private readonly bucket;

  constructor(options: S3Config) {
    let url;
    try {
      url = new URL(options.endpoint);
    } catch {
      throw new InvalidConfigError(`invalid endpoint ${options.endpoint}`);
    }
    const { hostname, origin } = url;
    this.id = `s3:${origin}/${options.bucket}`;
    this.bucket = options.bucket;
    this.client = new S3Client({
      requestHandler: new FetchHttpHandler(),
      requestChecksumCalculation: "WHEN_REQUIRED",
      responseChecksumValidation: "WHEN_REQUIRED",
      endpoint: options.endpoint,
      region: options.region ?? "auto",
      forcePathStyle: hostname === "localhost" || /^[\d.]+$|^\[/.test(hostname),
      credentials: {
        accessKeyId: options.accessKeyId,
        secretAccessKey: options.accessKeySecret,
      },
    });
  }

  async get(key: string, range?: { offset?: number; length?: number }) {
    try {
      const start = range?.offset ?? 0;
      const { Body } = await this.client.send(
        new GetObjectCommand({
          Bucket: this.bucket,
          Key: key,
          Range:
            range?.offset !== undefined || range?.length !== undefined
              ? `bytes=${start}-${range.length === undefined ? "" : start + range.length - 1}`
              : undefined,
        }),
      );
      return Body?.transformToWebStream() ?? null;
    } catch (err) {
      if (isNotFound(err)) return null;
      throw err;
    }
  }

  async put(key: string, data: ReadableStream<Uint8Array>, size: number) {
    if (size === 0) await data?.cancel();
    await this.client.send(
      new PutObjectCommand({
        Bucket: this.bucket,
        Key: key,
        Body:
          size === 0
            ? new Uint8Array()
            : data.pipeThrough(new FixedLengthStream(size)),
        ContentLength: size,
      }),
    );
  }

  async delete(keys: readonly string[]) {
    const results = await Promise.all(
      Array.from({ length: Math.ceil(keys.length / 1000) }, (_, i) =>
        this.client.send(
          new DeleteObjectsCommand({
            Bucket: this.bucket,
            Delete: {
              Objects: keys
                .slice(i * 1000, (i + 1) * 1000)
                .map((Key) => ({ Key })),
              Quiet: true,
            },
          }),
        ),
      ),
    );
    const errors = results.flatMap((r) => r.Errors ?? []);
    if (errors.length)
      throw new Error(errors.map((e) => `${e.Key}: ${e.Message}`).join("; "));
  }

  async head(key: string) {
    try {
      const { ContentLength } = await this.client.send(
        new HeadObjectCommand({ Bucket: this.bucket, Key: key }),
      );
      return { size: ContentLength ?? 0 };
    } catch (err) {
      if (isNotFound(err)) return null;
      throw err;
    }
  }

  readonly multipart: NonNullable<ObjectStore["multipart"]> = {
    minPartSize: 5 * 1024 * 1024,
    create: async (key) => {
      const { UploadId } = await this.client.send(
        new CreateMultipartUploadCommand({ Bucket: this.bucket, Key: key }),
      );
      if (!UploadId) throw new Error(`missing upload ID for ${key}`);
      return { uploadId: UploadId };
    },
    uploadPart: async (key, uploadId, partNumber, data, size) => {
      const { ETag } = await this.client.send(
        new UploadPartCommand({
          Bucket: this.bucket,
          Key: key,
          UploadId: uploadId,
          PartNumber: partNumber,
          Body: data.pipeThrough(new FixedLengthStream(size)),
          ContentLength: size,
        }),
      );
      if (!ETag)
        throw new Error(`missing ETag for part ${partNumber} of ${key}`);
      return { partNumber, etag: ETag };
    },
    complete: async (key, uploadId, parts) => {
      await this.client.send(
        new CompleteMultipartUploadCommand({
          Bucket: this.bucket,
          Key: key,
          UploadId: uploadId,
          MultipartUpload: {
            Parts: parts.map(({ partNumber, etag }) => ({
              PartNumber: partNumber,
              ETag: etag,
            })),
          },
        }),
      );
    },
    abort: async (key, uploadId) => {
      await this.client.send(
        new AbortMultipartUploadCommand({
          Bucket: this.bucket,
          Key: key,
          UploadId: uploadId,
        }),
      );
    },
  };
}
