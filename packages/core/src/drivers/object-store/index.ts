import type { ObjectStore } from "./interface";
import { R2ObjectStore, type R2Config } from "./r2";
import { S3ObjectStore, type S3Config } from "./s3";

export type { ObjectStore };
export type ObjectStoreConfig = R2Config | S3Config;

export function createObjectStore(config: ObjectStoreConfig): ObjectStore {
  return config.type === "r2"
    ? new R2ObjectStore(config)
    : new S3ObjectStore(config);
}
