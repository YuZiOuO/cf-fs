export { VirtualFileSystem } from "./vfs";
export { LockManager } from "./lock";
export { MountManager } from "./mount";

export type {
  Cred,
  Stat,
  MountRecord,
  VirtualFileSystem as IVirtualFileSystem,
} from "./interface";

export {
  FsError,
  EACCES,
  ENOENT,
  EEXIST,
  ENOTDIR,
  EISDIR,
  ENOTEMPTY,
  EXDEV,
  EBUSY,
  EINVAL,
  EIO,
} from "./errors";
