import {
  BlobServiceClient,
  isRestError,
  type HttpHeaders,
  type IHttpClient,
} from "@azure/storage-blob";
import { InvalidConfigError } from "../errors";
import type { ObjectStore } from "./interface";

const fetchHttpClient: IHttpClient = {
  async sendRequest(request) {
    const response = await fetch(request.url, {
      method: request.method,
      headers: request.headers.rawHeaders(),
      body: (typeof request.body === "function"
        ? (request.body as () => BodyInit | undefined)()
        : request.body) as BodyInit | undefined,
      signal: request.abortSignal as AbortSignal | undefined,
    });
    return {
      request,
      status: response.status,
      // Relies on @azure/core-http-compat's toPipelineResponse only calling headers.toJson().
      headers: {
        toJson: () => Object.fromEntries(response.headers),
      } as HttpHeaders,
      ...(response.ok && request.streamResponseStatusCodes?.has(response.status)
        ? {
            // Relies on RetriableReadableStream only calling .on() in its constructor
            // and @azure/core-http-compat spreading extra fields (browserStreamBody) onto _response.
            readableStreamBody: { on() {} } as never,
            browserStreamBody: response.body ?? undefined,
          }
        : { bodyAsText: await response.text() }),
    };
  },
};

export interface AzureConfig {
  type: "azure";
  connectionString: string;
  container: string;
}

export class AzureObjectStore implements ObjectStore {
  readonly id;
  private readonly service;
  private readonly container;

  constructor({ connectionString, container }: AzureConfig) {
    try {
      this.service = BlobServiceClient.fromConnectionString(connectionString, {
        httpClient: fetchHttpClient,
      });
    } catch (err) {
      throw new InvalidConfigError(
        Error.isError(err) ? err.message : "invalid Azure connection string",
      );
    }
    this.id = `azure:${new URL(this.service.url).origin}/${container}`;
    this.container = this.service.getContainerClient(container);
  }

  async get(key: string, range?: { offset?: number; length?: number }) {
    try {
      const { _response } = await this.container
        .getBlockBlobClient(key)
        .download(range?.offset ?? 0, range?.length);
      return (
        (_response as { browserStreamBody?: ReadableStream<Uint8Array> })
          .browserStreamBody ?? null
      );
    } catch (err) {
      if (isRestError(err) && err.statusCode === 404) return null;
      throw err;
    }
  }

  async put(key: string, data: ReadableStream<Uint8Array>, size: number) {
    if (size === 0) await data?.cancel();
    await this.container
      .getBlockBlobClient(key)
      .upload(
        size === 0
          ? new Uint8Array()
          : data.pipeThrough(new FixedLengthStream(size)),
        size,
      );
  }

  async delete(keys: readonly string[]) {
    const batch = this.service.getBlobBatchClient();
    const results = await Promise.all(
      Array.from({ length: Math.ceil(keys.length / 256) }, (_, i) =>
        batch.deleteBlobs(
          keys
            .slice(i * 256, (i + 1) * 256)
            .map((key) => this.container.getBlobClient(key)),
        ),
      ),
    );
    const errors = results.flatMap((r) =>
      r.subResponses.filter((s) => s.status >= 400 && s.status !== 404),
    );
    if (errors.length)
      throw new Error(
        errors
          .map((e) => `${e.status}: ${e.errorCode ?? e.statusMessage}`)
          .join("; "),
      );
  }

  async head(key: string) {
    try {
      const { contentLength } = await this.container
        .getBlockBlobClient(key)
        .getProperties();
      return { size: contentLength ?? 0 };
    } catch (err) {
      if (isRestError(err) && err.statusCode === 404) return null;
      throw err;
    }
  }

  readonly multipart: NonNullable<ObjectStore["multipart"]> = {
    minPartSize: 5 * 1024 * 1024,
    create: () => Promise.resolve({ uploadId: crypto.randomUUID() }),
    uploadPart: async (key, uploadId, partNumber, data, size) => {
      const blockId = btoa(
        `${uploadId}-${String(partNumber).padStart(6, "0")}`,
      );
      await this.container
        .getBlockBlobClient(key)
        .stageBlock(
          blockId,
          data.pipeThrough(new FixedLengthStream(size)),
          size,
        );
      return { partNumber, etag: blockId };
    },
    complete: async (key, _uploadId, parts) => {
      await this.container
        .getBlockBlobClient(key)
        .commitBlockList(parts.map(({ etag }) => etag));
    },
    abort: async () => {},
  };
}
