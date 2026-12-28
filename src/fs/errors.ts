export class FsError extends Error {
  constructor(message: string) {
    super(`${new.target.name}: ${message}`);
    this.name = new.target.name;
  }
}

export class EACCES extends FsError {}
export class ENOENT extends FsError {}
export class EEXIST extends FsError {}
export class ENOTDIR extends FsError {}
export class EISDIR extends FsError {}
export class ENOTEMPTY extends FsError {}
export class EXDEV extends FsError {}
export class EBUSY extends FsError {}
export class EINVAL extends FsError {}
export class EIO extends FsError {}

const classes = [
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
];

/**
 * Cloudflare RPC 跨边界序列化丢失原型链，instanceof 不可靠，但 name 保留。
 * 按 name 重建为本地类实例，使 instanceof 恢复可用。
 */
export function rethrow(err: unknown): never {
  if (Error.isError(err)) {
    for (const cls of classes) {
      if (err.name === cls.name)
        throw Object.assign(new cls(""), { message: err.message });
    }
  }
  throw err;
}
