import { constants } from "node:fs";
import { basename, dirname, join } from "node:path/posix";
import { Readable } from "node:stream";
import type { Request } from "express";
import { lookup } from "mime-types";
import {
  BadGatewayError,
  BadRequestError,
  ForbiddenError,
  MediaTypeNotSupportedError,
  MethodNotImplementedError,
  MethodNotSupportedError,
  PropertyIsProtectedError,
  PropertyNotFoundError,
  ResourceExistsError,
  ResourceNotFoundError,
  ResourceTreeNotCompleteError,
  type Adapter,
  type Lock,
  type Properties,
  type Resource,
  type User,
} from "nephele";
import {
  EACCES,
  EEXIST,
  EBUSY,
  ENOTEMPTY,
  EISDIR,
  ENOTDIR,
  ENOENT,
} from "../../fs/errors";
import type { Stat, VirtualFileSystem } from "../../fs/interface";
import * as shell from "../../shell";
import * as vPath from "../../vPath";

const propertiesKey = "user.nephele.properties";
const lockPrefix = "user.nephele.lock.";

type StoredLock = Omit<Lock, "resource" | "save" | "delete" | "date"> & {
  date: string;
  username: string;
  path: string;
};

function resourcePath(url: URL, baseUrl: URL) {
  if (url.origin !== baseUrl.origin) throw new BadGatewayError();
  try {
    return vPath.fromPathname(url.pathname);
  } catch {
    throw new BadRequestError("Invalid path");
  }
}

export class VfsAdapter implements Adapter {
  private readonly propfindXAttrs;

  constructor(
    readonly fs: VirtualFileSystem,
    readonly request: Request,
    readonly requestBody?: ReadableStream<Uint8Array> | null,
  ) {
    this.propfindXAttrs =
      request.method === "PROPFIND"
        ? new Map<string, Promise<Record<string, string>>>()
        : undefined;
  }

  readPropfindXAttrs(path: string) {
    const cache = this.propfindXAttrs;
    if (!cache) return;
    const cached = cache.get(path);
    if (cached) return cached;
    const attributes = this.fs.userOperations
      .listXAttrs(path)
      .then((values) =>
        Object.fromEntries(
          Object.entries(values).filter(
            ([key]) => key === propertiesKey || key.startsWith(lockPrefix),
          ),
        ),
      );
    cache.set(path, attributes);
    return attributes;
  }

  getComplianceClasses = () => Promise.resolve(["2"]);
  getAllowedMethods = () => Promise.resolve([]);
  getOptionsResponseCacheControl = () => Promise.resolve("no-store");
  isAuthorized = () => Promise.resolve(true);
  getMethod = (method: string) => {
    throw new MethodNotImplementedError(method);
  };

  async getResource(url: URL, baseUrl: URL) {
    const resource = new VfsResource(this, baseUrl, resourcePath(url, baseUrl));
    await resource.stat();
    return resource;
  }
  newResource = (url: URL, baseUrl: URL) =>
    Promise.resolve(new VfsResource(this, baseUrl, resourcePath(url, baseUrl)));
  newCollection = (url: URL, baseUrl: URL) =>
    Promise.resolve(
      new VfsResource(this, baseUrl, resourcePath(url, baseUrl), true),
    );
}

class VfsResource implements Resource {
  private snapshot?: Stat;
  private readonly fs;

  constructor(
    readonly adapter: VfsAdapter,
    readonly baseUrl: URL,
    private readonly path: string,
    private readonly collection = false,
  ) {
    this.fs = adapter.fs;
  }

  async stat() {
    return (this.snapshot ??= await this.fs.userOperations
      .stat(this.path)
      .catch((err) => {
        if (err instanceof ENOENT || err instanceof ENOTDIR)
          throw new ResourceNotFoundError(err.message);
        if (err instanceof EACCES) throw new ForbiddenError(err.message);
        throw err;
      }));
  }
  getLength = async () => (await this.stat()).size;
  async getEtag() {
    const { size, modifiedTime } = await this.stat();
    return `${size}-${modifiedTime}`;
  }
  async getMediaType() {
    return (await this.isCollection())
      ? null
      : lookup(this.path) || "application/octet-stream";
  }
  getCanonicalName = () => Promise.resolve(basename(this.path));
  getCanonicalPath = () => Promise.resolve(this.path);
  getCanonicalUrl = async () =>
    new URL(
      vPath.toPathname(this.path, await this.isCollection()),
      this.baseUrl,
    );
  isCollection = () =>
    Promise.resolve(
      this.snapshot ? this.snapshot.kind === "dir" : this.collection,
    );
  async getInternalMembers() {
    const names = await this.fs.userOperations
      .readdir(this.path)
      .catch((err) => {
        if (err instanceof ENOENT) throw new ResourceNotFoundError(err.message);
        if (err instanceof ENOTDIR)
          throw new MethodNotSupportedError(err.message);
        if (err instanceof EACCES) throw new ForbiddenError(err.message);
        throw err;
      });
    return Promise.all(
      names.map((name) =>
        this.adapter.getResource(
          new URL(vPath.toPathname(join(this.path, name)), this.baseUrl),
          this.baseUrl,
        ),
      ),
    );
  }

  async getStream(range?: { start: number; end: number }) {
    const stream = await this.fs.userOperations
      .pread(this.path, range?.start, range && range.end - range.start + 1)
      .catch((err) => {
        if (err instanceof ENOENT || err instanceof ENOTDIR)
          throw new ResourceNotFoundError(err.message);
        if (err instanceof EISDIR)
          throw new MethodNotSupportedError(err.message);
        if (err instanceof EACCES) throw new ForbiddenError(err.message);
        throw err;
      });
    // Keep the native body unlocked until a Node consumer actually reads it.
    return Object.assign(
      Readable.from(
        (async function* () {
          yield* stream ?? [];
        })(),
        { objectMode: false },
      ),
      { __webBody: stream },
    );
  }

  async setStream(input: Readable) {
    if (await this.isCollection()) throw new MethodNotSupportedError();
    const encoding = this.adapter.request.get("Content-Encoding");
    if (encoding && encoding !== "identity")
      throw new MediaTypeNotSupportedError("Unsupported upload encoding");
    const size = Number(this.adapter.request.get("Content-Length"));
    if (!Number.isSafeInteger(size) || size < 0)
      throw new BadRequestError("Content-Length is required for PUT");
    await this.fs.userOperations
      .pwrite(
        this.path,
        (this.adapter.requestBody ??
          Readable.toWeb(input)) as unknown as ReadableStream<Uint8Array>,
        size,
        { flags: constants.O_CREAT | constants.O_TRUNC, mode: "rw-------" },
      )
      .catch((err) => {
        if (err instanceof ENOENT || err instanceof ENOTDIR)
          throw new ResourceTreeNotCompleteError(err.message);
        if (err instanceof EISDIR)
          throw new MethodNotSupportedError(err.message);
        if (err instanceof EACCES) throw new ForbiddenError(err.message);
        throw err;
      });
    this.snapshot = undefined;
  }

  async create() {
    try {
      if (this.collection)
        await this.fs.userOperations.mkdir(this.path, "rwx------");
      else
        await this.fs.userOperations.pwrite(
          this.path,
          new Response().body as ReadableStream<Uint8Array>,
          0,
          { flags: constants.O_CREAT | constants.O_TRUNC, mode: "rw-------" },
        );
    } catch (err) {
      if (err instanceof ENOENT || err instanceof ENOTDIR)
        throw new ResourceTreeNotCompleteError(err.message);
      if (err instanceof EEXIST || err instanceof EISDIR)
        throw new ResourceExistsError(err.message);
      if (err instanceof EACCES) throw new ForbiddenError(err.message);
      throw err;
    }
    await this.stat();
  }

  async delete() {
    if (this.path === "/") throw new ForbiddenError();
    try {
      await this.fs.userOperations.remove(this.path);
    } catch (err) {
      if (err instanceof ENOENT || err instanceof ENOTDIR)
        throw new ResourceNotFoundError(err.message);
      if (
        err instanceof EACCES ||
        err instanceof ENOTEMPTY ||
        err instanceof EBUSY
      )
        throw new ForbiddenError(err.message);
      throw err;
    }
  }

  async copy(destination: URL, baseUrl: URL) {
    const path = this.destination(destination, baseUrl);
    try {
      await shell.cp(this.fs, this.path, path);
    } catch (err) {
      if (err instanceof ENOENT || err instanceof ENOTDIR) {
        await this.fs.userOperations.stat(this.path).catch((sourceError) => {
          if (sourceError instanceof ENOENT || sourceError instanceof ENOTDIR)
            throw new ResourceNotFoundError(sourceError.message);
          throw sourceError;
        });
        throw new ResourceTreeNotCompleteError(err.message);
      }
      if (err instanceof EEXIST) throw new ResourceExistsError(err.message);
      if (
        err instanceof EACCES ||
        err instanceof EISDIR ||
        err instanceof shell.InvalidDestinationError
      )
        throw new ForbiddenError(err.message);
      throw err;
    }
  }

  async move(destination: URL, baseUrl: URL) {
    const path = this.destination(destination, baseUrl);
    const sourceLocks = await this.getLocks();
    try {
      await shell.mv(this.fs, this.path, path);
    } catch (err) {
      if (err instanceof ENOENT)
        throw new ResourceTreeNotCompleteError(err.message);
      if (err instanceof EEXIST) throw new ResourceExistsError(err.message);
      if (
        err instanceof EACCES ||
        err instanceof ENOTDIR ||
        err instanceof EISDIR ||
        err instanceof ENOTEMPTY ||
        err instanceof EBUSY ||
        err instanceof shell.InvalidDestinationError
      )
        throw new ForbiddenError(err.message);
      throw err;
    }
    await Promise.all(
      sourceLocks.map(({ token }) => this.deleteLock(path, token)),
    );
  }

  private destination(url: URL, baseUrl: URL) {
    const path = resourcePath(url, baseUrl);
    if (path === this.path || path.startsWith(`${this.path}/`))
      throw new ForbiddenError();
    return path;
  }

  getProperties(): Promise<Properties> {
    const deadProperties = async () => {
      const value = await (
        this.adapter
          .readPropfindXAttrs(this.path)
          ?.then((values) => values[propertiesKey]) ??
        this.fs.userOperations.getXAttr(this.path, propertiesKey)
      ).catch((err) => {
        if (err instanceof ENOENT || err instanceof ENOTDIR)
          throw new ResourceNotFoundError(err.message);
        if (err instanceof EACCES) throw new ForbiddenError(err.message);
        throw err;
      });
      return JSON.parse(value ?? "{}") as Record<string, string | object>;
    };
    const live = {
      creationdate: async () =>
        new Date((await this.stat()).modifiedTime).toISOString(),
      displayname: this.getCanonicalName,
      getcontentlanguage: () => "",
      getcontentlength: async () => String(await this.getLength()),
      getcontenttype: async () => (await this.getMediaType()) ?? "",
      getetag: async () => `"${await this.getEtag()}"`,
      getlastmodified: async () =>
        new Date((await this.stat()).modifiedTime).toUTCString(),
      resourcetype: async () =>
        (await this.isCollection()) ? { collection: {} } : "",
      supportedlock: () => ({
        lockentry: ["exclusive", "shared"].map((scope) => ({
          lockscope: { [scope]: {} },
          locktype: { write: {} },
        })),
      }),
    };
    const names = Object.keys(live);
    const protectedNames = new Set([
      ...names.filter(
        (name) => name !== "displayname" && name !== "getcontentlanguage",
      ),
      "lockdiscovery",
    ]);

    const get = async (name: string) => {
      const getLive =
        Object.hasOwn(live, name) && live[name as keyof typeof live];
      if (getLive && protectedNames.has(name)) return getLive();
      const dead = await deadProperties();
      if (Object.hasOwn(dead, name)) return dead[name];
      if (getLive) return getLive();
      throw new PropertyNotFoundError(name);
    };
    const runInstructions: Properties["runInstructions"] = async (
      instructions,
    ) => {
      const errors: [string, Error][] = instructions
        .filter(([, name]) => protectedNames.has(name))
        .map(([, name]) => [name, new PropertyIsProtectedError(name)]);
      if (errors.length) return errors;
      if (!instructions.length) return;

      try {
        const lockToken = await this.fs.userOperations.flock(this.path);
        try {
          await this.fs.userOperations.setXAttr(
            this.path,
            propertiesKey,
            JSON.stringify({
              ...(await deadProperties()),
              ...Object.fromEntries(
                instructions.map(([action, name, value]) => [
                  name,
                  action === "set" ? ((value as unknown) ?? "") : undefined,
                ]),
              ),
            }),
          );
        } finally {
          await this.fs.userOperations.funlock(lockToken);
        }
      } catch (err) {
        if (err instanceof EACCES) throw new ForbiddenError(err.message);
        const error =
          err instanceof ENOENT || err instanceof ENOTDIR
            ? new ResourceNotFoundError(err.message)
            : err;
        if (!(error instanceof ResourceNotFoundError)) throw error;
        return instructions.map(([, name]) => [name, error]);
      }
    };
    const set: Properties["set"] = async (name, value) => {
      const errors = await runInstructions([["set", name, value]]);
      if (errors?.length) throw errors[0][1];
    };
    const remove: Properties["remove"] = async (name) => {
      const errors = await runInstructions([["remove", name, undefined]]);
      if (errors?.length) throw errors[0][1];
    };
    const listLive = () => Promise.resolve([...names]);
    const listDead = async () => Object.keys(await deadProperties());
    const list = async () => [...new Set([...names, ...(await listDead())])];
    const getAll = async () => ({
      ...Object.fromEntries(
        await Promise.all(
          Object.entries(live).map(
            async ([name, value]) => [name, await value()] as const,
          ),
        ),
      ),
      ...(await deadProperties()),
    });
    return Promise.resolve({
      resource: this,
      get,
      getByUser: get,
      set,
      setByUser: set,
      remove,
      removeByUser: remove,
      runInstructions,
      runInstructionsByUser: runInstructions,
      getAll,
      getAllByUser: getAll,
      list,
      listByUser: list,
      listLive,
      listLiveByUser: listLive,
      listDead,
      listDeadByUser: listDead,
    });
  }

  getLocks = async (user?: User) => {
    let location = this.path;
    const listXAttrs = (path: string) =>
      this.adapter.readPropfindXAttrs(path) ??
      this.fs.userOperations.listXAttrs(path);
    const attributes = await listXAttrs(this.path).catch((err) => {
      if (err instanceof EACCES) throw new ForbiddenError(err.message);
      if (!(err instanceof ENOENT)) throw err;
      location = dirname(this.path);
      return listXAttrs(location).catch((err) => {
        if (err instanceof ENOENT) return {};
        if (err instanceof EACCES) throw new ForbiddenError(err.message);
        throw err;
      });
    });
    return Object.entries(attributes).flatMap(([key, value]) => {
      if (!key.startsWith(lockPrefix) || !value) return [];
      const {
        date,
        path,
        username: principal,
        ...data
      } = JSON.parse(value) as StoredLock;
      if (path !== this.path || (user && user.username !== principal))
        return [];
      return [
        this.createLock(principal, { ...data, date: new Date(date) }, location),
      ];
    });
  };

  getLocksByUser = this.getLocks;
  createLockForUser = (user: User) =>
    Promise.resolve(this.createLock(user.username));

  private createLock(
    username: string,
    data?: Partial<Omit<Lock, "resource" | "save" | "delete">>,
    location = this.path,
  ): Lock {
    const { path, deleteLock } = this;
    const fs = this.fs.userOperations;
    return {
      resource: this,
      token: "",
      date: new Date(),
      timeout: 0,
      scope: "exclusive",
      depth: "0",
      provisional: true,
      owner: undefined,
      ...data,
      async save() {
        const { token, date, timeout, scope, depth, provisional } = this;
        const key = lockPrefix + token;
        const value = JSON.stringify({
          token,
          date: date.toISOString(),
          timeout,
          scope,
          depth,
          provisional,
          owner: this.owner as unknown,
          username,
          path,
        } satisfies StoredLock);
        try {
          await fs.setXAttr(path, key, value);
        } catch (err) {
          if (err instanceof EACCES) throw new ForbiddenError(err.message);
          if (!(err instanceof ENOENT)) throw err;
          if (!provisional) throw new ResourceNotFoundError(err.message);
          location = dirname(path);
          await fs.setXAttr(location, key, value).catch((err) => {
            if (err instanceof ENOENT || err instanceof ENOTDIR)
              throw new ResourceTreeNotCompleteError(err.message);
            if (err instanceof EACCES) throw new ForbiddenError(err.message);
            throw err;
          });
          return;
        }
        if (location !== path) {
          await fs.setXAttr(location, key, "");
          location = path;
        }
      },
      delete() {
        return deleteLock(location, this.token);
      },
    };
  }

  private deleteLock = (path: string, token: string) =>
    this.fs.userOperations
      .setXAttr(path, lockPrefix + token, "")
      .catch((err) => {
        if (err instanceof ENOENT || err instanceof ENOTDIR)
          throw new ResourceNotFoundError(err.message);
        if (err instanceof EACCES) throw new ForbiddenError(err.message);
        throw err;
      });
}
