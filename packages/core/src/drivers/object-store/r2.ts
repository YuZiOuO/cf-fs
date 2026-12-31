import { env } from "cloudflare:workers";
import { InvalidConfigError } from "../errors";
import type { ObjectStore } from "./interface";

export interface R2Config {
  type: "r2";
  binding: string;
}

export class R2ObjectStore implements ObjectStore {
  readonly id;
  private readonly binding;

  constructor({ binding }: R2Config) {
    this.id = `r2:${binding}`;
    this.binding = binding;
  }

  private get bucket() {
    const bucket = Reflect.get(env, this.binding) as R2Bucket | undefined;
    if (!bucket)
      throw new InvalidConfigError(`missing R2 binding ${this.binding}`);
    return bucket;
  }

  async get(key: string, range?: { offset?: number; length?: number }) {
    const object = await this.bucket.get(key, {
      range:
        range?.offset !== undefined
          ? { offset: range.offset, length: range.length }
          : range?.length !== undefined
            ? { length: range.length }
            : undefined,
    });
    return object?.body ?? null;
  }

  async put(key: string, data: ReadableStream<Uint8Array>, size: number) {
    if (size === 0) {
      await data?.cancel();
      if (!(await this.bucket.put(key, new Uint8Array())))
        throw new Error(`failed to write ${key}`);
      return;
    }
    const { readable, writable } = new FixedLengthStream(size);
    const [object] = await Promise.all([
      this.bucket.put(key, readable),
      data.pipeTo(writable),
    ]);
    if (!object) throw new Error(`failed to write ${key}`);
  }

  async delete(keys: readonly string[]) {
    await Promise.all(
      Array.from({ length: Math.ceil(keys.length / 1000) }, (_, i) =>
        this.bucket.delete(keys.slice(i * 1000, (i + 1) * 1000)),
      ),
    );
  }

  async head(key: string) {
    const object = await this.bucket.head(key);
    return object ? { size: object.size } : null;
  }

  readonly multipart: NonNullable<ObjectStore["multipart"]> = {
    minPartSize: 5 * 1024 * 1024,
    create: async (key) => ({
      uploadId: (await this.bucket.createMultipartUpload(key)).uploadId,
    }),
    uploadPart: async (key, uploadId, partNumber, data, size) => {
      const { readable, writable } = new FixedLengthStream(size);
      const [part] = await Promise.all([
        this.bucket
          .resumeMultipartUpload(key, uploadId)
          .uploadPart(partNumber, readable),
        data.pipeTo(writable),
      ]);
      return part;
    },
    complete: async (key, uploadId, parts) => {
      await this.bucket
        .resumeMultipartUpload(key, uploadId)
        .complete([...parts]);
    },
    abort: async (key, uploadId) => {
      await this.bucket.resumeMultipartUpload(key, uploadId).abort();
    },
  };
}
