export { VirtualFileSystem } from "./vfs";
export { LockManager } from "./lock";
export { MountManager } from "./mount";
import { VirtualFileSystem } from "./vfs";
import type { Cred } from "./interface";

export function createFileSystem(env: CloudflareBindings, cred: Cred) {
  return new VirtualFileSystem(env.LockManager, env.MountManager, cred);
}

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
