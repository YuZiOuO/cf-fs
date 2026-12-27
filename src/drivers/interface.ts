import type { Permission } from "unix-permissions";

export type InodeIndex = number;
export type Dentry = string;

export type InodeBase = {
  index: InodeIndex;
  uid: number;
  gid: number;
  size: number;
  permission: Permission;
  accessTime: number;
  modifiedTime: number;
  inodeOperations: {
    getXAttr(key: string): string | null;
    setXAttr(key: string, value: string): boolean;
    deleteXAttr(key: string): boolean;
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
  namespaceOperations: {
    lookup(name: Dentry): InodeIndex | null;
    create(dentry: Dentry, inode: InodeIndex): void;
    delete(dentry: Dentry): void;
    list(): Map<Dentry, InodeIndex>;
  };
}

export type Inode = FileInode | DirInode;

export interface SuperBlock {
  readonly id: string;
  createInode<K extends Inode["kind"]>(init: {
    kind: K;
    permission: Permission;
    uid: number;
    gid: number;
  }): Promise<{ inode: Extract<Inode, { kind: K }>; readonly version: number }>;
  getInode(i: InodeIndex): Promise<{ inode: Inode; readonly version: number }>;
  compareExchangeInode(change: {
    compare?: readonly (readonly [index: InodeIndex, version: number])[];
    exchange: readonly Inode[];
  }): Promise<void>;
}
