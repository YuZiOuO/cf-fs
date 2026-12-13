import { constants } from "node:fs";
import { join, resolve } from "node:path/posix";
import { ENOENT, EXDEV } from "../fs/errors";
import type { VirtualFileSystem } from "../fs/interface";
import * as vPath from "../vPath";

export class ShellError extends Error {
  constructor(message: string) {
    super(message);
    this.name = new.target.name;
  }
}

export class InvalidDestinationError extends ShellError {}

export async function touch(fs: VirtualFileSystem, path: string) {
  try {
    await fs.userOperations.stat(path);
  } catch (err) {
    if (!(err instanceof ENOENT)) throw err;
    await fs.userOperations.splice(
      path,
      new Blob().stream() as ReadableStream<Uint8Array>,
      0,
    );
  }
}

export async function cp(
  fs: VirtualFileSystem,
  from: string,
  to: string,
  options?: { recursive?: boolean },
) {
  const source = resolve("/", from);
  const target = resolve("/", to);
  if (vPath.isWithin(target, source))
    throw new InvalidDestinationError(`${from} -> ${to}`);

  const stat = await fs.userOperations.stat(from);
  if (stat.kind === "dir") {
    await fs.userOperations.mkdir(to);
  } else {
    const input = await fs.userOperations.pread(from);
    try {
      await fs.userOperations.splice(
        to,
        input,
        stat.size,
        0,
        constants.O_TRUNC,
      );
    } catch (err) {
      await input.cancel().catch(() => {});
      throw err;
    }
  }

  await fs.userOperations.chmod(to, stat.permission);
  for (const [key, value] of Object.entries(
    await fs.userOperations.listXAttrs(from),
  ))
    await fs.userOperations.setXAttr(to, key, value);

  if (stat.kind === "dir" && options?.recursive)
    for (const name of await fs.userOperations.readdir(from))
      await cp(fs, join(from, name), join(to, name), options);
}

export async function rm(
  fs: VirtualFileSystem,
  path: string,
  options?: { recursive?: boolean },
) {
  if (options?.recursive && (await fs.userOperations.stat(path)).kind === "dir")
    for (const name of await fs.userOperations.readdir(path))
      await rm(fs, join(path, name), options);
  await fs.userOperations.remove(path);
}

export async function mv(fs: VirtualFileSystem, from: string, to: string) {
  try {
    await fs.userOperations.rename(from, to);
  } catch (err) {
    if (!(err instanceof EXDEV)) throw err;
    await cp(fs, from, to, { recursive: true });
    await rm(fs, from, { recursive: true });
  }
}
