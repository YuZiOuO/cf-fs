export interface ObjectStore {
  readonly id: string;
  get(
    key: string,
    range?: { offset?: number; length?: number },
  ): Promise<ReadableStream<Uint8Array> | null>;
  put(
    key: string,
    data: ReadableStream<Uint8Array>,
    size: number,
  ): Promise<void>;
  delete(keys: readonly string[]): Promise<void>;
  head(key: string): Promise<{ size: number } | null>;
  readonly multipart?: {
    readonly minPartSize: number;
    create(key: string): Promise<{ uploadId: string }>;
    uploadPart(
      key: string,
      uploadId: string,
      partNumber: number,
      data: ReadableStream<Uint8Array>,
      size: number,
    ): Promise<{ partNumber: number; etag: string }>;
    complete(
      key: string,
      uploadId: string,
      parts: readonly { partNumber: number; etag: string }[],
    ): Promise<void>;
    abort(key: string, uploadId: string): Promise<void>;
  };
}
