import { AzureObjectStore, type AzureConfig } from "./azure";
import type { ObjectStore } from "./interface";
import { R2ObjectStore, type R2Config } from "./r2";
import { S3ObjectStore, type S3Config } from "./s3";

export type { ObjectStore };
export type ObjectStoreConfig = R2Config | S3Config | AzureConfig;

export function createObjectStore(config: ObjectStoreConfig): ObjectStore {
  switch (config.type) {
    case "r2":
      return new R2ObjectStore(config);
    case "s3":
      return new S3ObjectStore(config);
    case "azure":
      return new AzureObjectStore(config);
  }
}
