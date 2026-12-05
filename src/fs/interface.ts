import { Permission } from "unix-permissions";

export type InodeIndex = number;
export type Dentry = string;

export type InodeBase = {
  index: InodeIndex;
  size: number;
  permission: Permission;
  accessTime: number;
  modifiedTime: number;
  inodeOperations: {
    getXAttr(key: string): string | null;
    setXAttr(key: string, value: string): boolean;
    listXAttr(): Map<string, string>;
  };
};

export interface FileInode extends InodeBase {
  readonly kind: "file";
  fileOperations: {
    read(offset?: number, length?: number): Promise<ReadableStream<Uint8Array>>;
    // Returns the number of bytes spliced from data.
    splice(
      data: ReadableStream<Uint8Array>,
      size: number,
      offset?: number,
      flags?: number,
    ): Promise<number>;
  };
}

export interface DirInode extends InodeBase {
  readonly kind: "dir";
  namespace: Map<Dentry, InodeIndex>; // hack: this was a suggested impl, init here for implmentation simplcity
  namespaceOperations: {
    lookup(name: Dentry): InodeIndex | null;
    create(dentry: Dentry, inode: InodeIndex): void;
    delete(dentry: Dentry): void;
  };
}

export type Inode = FileInode | DirInode;

export interface Stat {
  kind: Inode["kind"];
  size: number;
  permission: Permission;
  modifiedTime: number;
}

export interface SuperBlock {
  createInode<K extends Inode["kind"]>(
    kind: K,
    permission: Permission,
  ): Promise<{ inode: Extract<Inode, { kind: K }>; readonly version: number }>;
  getInode(i: InodeIndex): Promise<{ inode: Inode; readonly version: number }>;
  compareExchangeInode(change: {
    compare?: readonly (readonly [index: InodeIndex, version: number])[];
    exchange: readonly Inode[];
  }): Promise<void>;
}

export interface VirtualFileSystem {
  register_filesystem(b: SuperBlock, path: Dentry): void;
  unregister_filesystem(b: SuperBlock): void;

  userOperations: {
    splice(
      path: Dentry,
      data: ReadableStream<Uint8Array>,
      size: number,
      offset?: number,
      flags?: number,
    ): Promise<void>;
    read(
      path: Dentry,
      offset?: number,
      length?: number,
    ): Promise<ReadableStream<Uint8Array>>;
    mkdir(path: Dentry): Promise<void>;
    remove(path: Dentry): Promise<void>;
    rename(from: Dentry, to: Dentry): Promise<void>;
    list(path: Dentry): Promise<Dentry[]>;
    stat(path: Dentry): Promise<Stat>;
    chmod(path: Dentry, mode: Permission): Promise<void>;
    getXAttr(path: Dentry, key: string): Promise<string | null>;
    setXAttr(path: Dentry, key: string, value: string): Promise<void>;
    listXAttrs(path: Dentry): Promise<Record<string, string>>;
    flock(path: Dentry): Promise<string>;
    funlock(lockToken: string): Promise<void>;
  };
}
