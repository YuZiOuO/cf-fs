export interface AuthContext {
  accountId: string;
  token: string;
}

export interface ClientOptions {
  /** 每次需要认证时调用；实现方负责刷新与缓存策略 */
  auth: () => AuthContext | Promise<AuthContext>;
}

export interface Instance {
  tag: string;
  /** cf-fs-<sha256(tag) 前 32 位> */
  worker: string;
  url: string;
  customDomains: string[];
}

export interface DeployOptions {
  tag: string;
  username?: string;
  password?: string;
}

export type Mount =
  | { path: string; type: "r2"; binding: string; bucket: string }
  | {
      path: string;
      type: "s3";
      endpoint: string;
      bucket: string;
      region?: string;
    };

export type MountOptions =
  | {
      tag: string;
      path: string;
      type: "r2";
      /** 托管 bucket 名后缀，bucket = `${worker}-${name}`，默认 "default" */
      name?: string;
    }
  | {
      tag: string;
      path: string;
      type: "s3";
      endpoint: string;
      bucket: string;
      accessKeyId: string;
      accessKeySecret: string;
      region?: string;
    };

export interface UnmountOptions {
  tag: string;
  path: string;
}

export interface InstanceOperations {
  list(): Promise<Instance[]>;
  deploy(options: DeployOptions): Promise<Instance>;
  destroy(tag: string): Promise<void>;
}

export interface MountOperations {
  list(tag: string): Promise<Mount[]>;
  mount(options: MountOptions): Promise<Mount>;
  unmount(options: UnmountOptions): Promise<void>;
}

export interface Certificate {
  id: string;
  expiresOn: string;
}

export interface DomainOperations {
  attach(options: { tag: string; hostname: string }): Promise<{ url: string }>;
  detach(options: { hostname: string }): Promise<void>;
  /** 签发客户端证书；返回 PKCS#12 字节，由调用方决定写盘 */
  issueCertificate(options: {
    hostname: string;
  }): Promise<{ certificateId: string; pfx: Uint8Array }>;
  listCertificates(options: { hostname: string }): Promise<Certificate[]>;
  revokeCertificate(options: {
    hostname: string;
    certificateId: string;
  }): Promise<void>;
}
