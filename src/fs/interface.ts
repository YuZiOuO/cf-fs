import type { Permission } from "unix-permissions";
import type { Dentry, Inode, MountConfig } from "../drivers";

export interface Stat {
  kind: Inode["kind"];
  size: number;
  permission: Permission;
  modifiedTime: number;
}

export type MountRecord = { path: Dentry; config: MountConfig };

export interface VirtualFileSystem {
  mount(path: Dentry, config: MountConfig): Promise<void>;
  umount2(path: Dentry, flags: 2): Promise<void>;
  listMounts(): Promise<MountRecord[]>;

  userOperations: {
    splice(
      path: Dentry,
      data: ReadableStream<Uint8Array>,
      size: number,
      offset?: number,
      flags?: number,
    ): Promise<void>;
    pread(
      path: Dentry,
      offset?: number,
      length?: number,
    ): Promise<ReadableStream<Uint8Array>>;
    mkdir(path: Dentry): Promise<void>;
    remove(path: Dentry): Promise<void>;
    rename(from: Dentry, to: Dentry): Promise<void>;
    readdir(path: Dentry): Promise<Dentry[]>;
    stat(path: Dentry): Promise<Stat>;
    chmod(path: Dentry, mode: Permission): Promise<void>;
    getXAttr(path: Dentry, key: string): Promise<string | null>;
    setXAttr(path: Dentry, key: string, value: string): Promise<void>;
    listXAttrs(path: Dentry): Promise<Record<string, string>>;
    flock(path: Dentry): Promise<string>;
    funlock(lockToken: string): Promise<void>;
  };
}
