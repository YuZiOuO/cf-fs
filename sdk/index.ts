import { Context } from "./context";
import { CfFsError, type CfFsErrorCode } from "./errors";
import { Domains } from "./domains";
import { Instances } from "./instances";
import { Mounts } from "./mounts";
import type * as Types from "./types";

export class CfFs {
  static readonly Error = CfFsError;

  readonly instances: Instances;
  readonly mounts: Mounts;
  readonly domains: Domains;

  constructor(options: Types.ClientOptions) {
    const ctx = new Context(options);
    this.instances = new Instances(ctx);
    this.mounts = new Mounts(ctx);
    this.domains = new Domains(ctx);
  }
}

export type { CfFsErrorCode } from "./errors";

export declare namespace CfFs {
  export type Options = Types.ClientOptions;
  export type AuthContext = Types.AuthContext;
  export type Instance = Types.Instance;
  export type DeployOptions = Types.DeployOptions;
  export type InstanceOperations = Types.InstanceOperations;
  export type Mount = Types.Mount;
  export type MountOptions = Types.MountOptions;
  export type MountOperations = Types.MountOperations;
  export type UnmountOptions = Types.UnmountOptions;
  export type Certificate = Types.Certificate;
  export type DomainOperations = Types.DomainOperations;
  export type ErrorCode = CfFsErrorCode;
}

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

export default CfFs;
