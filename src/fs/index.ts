export { VirtualFileSystem } from "./vfs";
export { LockManager } from "./lock";
export { MountManager } from "./mount";
import { VirtualFileSystem } from "./vfs";

export function createFileSystem(env: CloudflareBindings) {
  return new VirtualFileSystem(env.LockManager, env.MountManager);
}

// 契约类型（VFS 侧公开 API 的类型标注）
export type {
  Stat,
  MountRecord,
  VirtualFileSystem as IVirtualFileSystem,
} from "./interface";

export {
  FsError,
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
