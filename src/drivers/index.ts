import type { SuperBlock } from "./interface";
import { DurableObjectSuperBlock } from "./do-superblock";
import type { ObjectStoreConfig } from "./object-store";

export { DurableObjectSuperBlockState } from "./do-superblock";
export {
  SuperBlockError,
  ConflictError,
  InvalidConfigError,
  InternalError,
} from "./errors";
export type { ObjectStoreConfig as MountConfig };
export type {
  InodeIndex,
  Dentry,
  InodeBase,
  FileInode,
  DirInode,
  Inode,
  SuperBlock,
} from "./interface";

export function createSuperBlock(config: ObjectStoreConfig): SuperBlock {
  return new DurableObjectSuperBlock(config);
}
