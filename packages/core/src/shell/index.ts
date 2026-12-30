import { Buffer } from "node:buffer";
import { constants } from "node:fs";
import { join, resolve } from "node:path/posix";
import type { MountConfig } from "../drivers";
import { EEXIST, ENOENT, EXDEV } from "../fs/errors";
import type { VirtualFileSystem } from "../fs/interface";
import * as vPath from "../vPath";

export class ShellError extends Error {
  constructor(message: string) {
    super(message);
    this.name = new.target.name;
  }
}

export class InvalidDestinationError extends ShellError {}

export async function ls(fs: VirtualFileSystem, path: string) {
  const entries = await Promise.all(
    (await fs.userOperations.readdir(path)).map(async (name) => ({
      name,
      ...(await fs.userOperations.stat(join(path, name))),
    })),
  );
  return entries.sort(
    (a, b) =>
      Number(b.kind === "dir") - Number(a.kind === "dir") ||
      Buffer.compare(Buffer.from(a.name), Buffer.from(b.name)),
  );
}

export async function findmnt(fs: VirtualFileSystem) {
  return (await fs.listMounts()).map(({ path, config }) => {
    switch (config.type) {
      case "r2":
        return { path, config };
      case "s3": {
        const { accessKeySecret: _, ...rest } = config;
        return { path, config: rest };
      }
      case "azure": {
        const { connectionString: _, ...rest } = config;
        return { path, config: rest };
      }
    }
  });
}

export async function mkdir(
  fs: VirtualFileSystem,
  path: string,
  options?: { recursive?: boolean },
) {
  if (!options?.recursive) {
    await fs.userOperations.mkdir(path, "rwxr-xr-x");
    return;
  }
  const parts = resolve("/", path).split("/").filter(Boolean);
  for (let i = 1; i <= parts.length; i++)
    await fs.userOperations
      .mkdir(`/${parts.slice(0, i).join("/")}`, "rwxr-xr-x")
      .catch((e) => {
        if (!(e instanceof EEXIST)) throw e;
      });
}

export async function mount(
  fs: VirtualFileSystem,
  path: string,
  config: MountConfig,
) {
  await fs.mount(path, config).catch(async (err) => {
    if (!(err instanceof ENOENT)) throw err;
    await mkdir(fs, path, { recursive: true });
    await fs.mount(path, config);
  });
}

export const umount = (fs: VirtualFileSystem, path: string) =>
  fs.umount2(path, 2);

export async function touch(fs: VirtualFileSystem, path: string) {
  try {
    await fs.userOperations.stat(path);
  } catch (err) {
    if (!(err instanceof ENOENT)) throw err;
    await fs.userOperations.pwrite(path, new Blob().stream(), 0, {
      flags: constants.O_CREAT,
      mode: "rw-r-----",
    });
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
    await fs.userOperations.mkdir(to, stat.permission);
  } else {
    const input = await fs.userOperations.pread(from);
    try {
      await fs.userOperations.pwrite(to, input, stat.size, {
        flags: constants.O_CREAT | constants.O_TRUNC,
        mode: stat.permission,
      });
    } catch (err) {
      await input.cancel().catch(() => {});
      throw err;
    }
  }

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
