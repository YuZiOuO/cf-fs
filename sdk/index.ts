import { CfFsContext } from "./context";
import { DomainOps } from "./domains";
import { InstanceOps } from "./instances";
import { MountOps } from "./mounts";
import type { ClientOptions } from "./types";

export type {
  AuthContext,
  Certificate,
  ClientOptions,
  DeployOptions,
  DomainOperations,
  Instance,
  InstanceOperations,
  Mount,
  MountOperations,
  MountOptions,
  UnmountOptions,
} from "./types";

export { CfFsError } from "./errors";
export type { CfFsErrorCode } from "./errors";

export class CfFsClient {
  readonly instances: InstanceOps;
  readonly mounts: MountOps;
  readonly domains: DomainOps;

  constructor(options: ClientOptions) {
    const ctx = new CfFsContext(options);
    this.instances = new InstanceOps(ctx);
    this.mounts = new MountOps(ctx);
    this.domains = new DomainOps(ctx);
  }
}
