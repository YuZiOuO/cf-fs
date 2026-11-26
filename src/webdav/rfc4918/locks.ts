import { dirname } from "node:path/posix";
import { HTTPException } from "hono/http-exception";
import { NotFoundError } from "../../fs";
import { parseProperty, serializeProperty } from "../core/xml";
import type { Path, UserOperations } from "../core/types";
import type {
  Lock,
  LockDepth,
  LockRequest,
  LockScope,
  LockToken,
} from "./types";

const LOCK_XATTR = "user.webdav.lock";

interface StoredLock {
  token: LockToken;
  scope: LockScope;
  depth: LockDepth;
  expiresAt: number | null;
  owner?: string;
}

const util = {
  isActive: (lock: StoredLock) =>
    lock.expiresAt === null || lock.expiresAt > Date.now(),

  toLock: (lock: StoredLock): Lock => ({
    token: lock.token,
    scope: lock.scope,
    depth: lock.depth,
    ...(lock.expiresAt !== null && {
      timeout: Math.max(0, Math.ceil((lock.expiresAt - Date.now()) / 1000)),
    }),
    ...(lock.owner && { owner: parseProperty(lock.owner).element }),
  }),

  ancestors: (path: Path): Path[] =>
    path === "/" ? ["/"] : [path, ...util.ancestors(dirname(path) || "/")],

  expiry: (timeout: Lock["timeout"]) =>
    timeout === undefined || timeout === "infinite"
      ? null
      : Date.now() + timeout * 1000,
};

export class Locks {
  constructor(private readonly fs: UserOperations) {}

  private async read(path: Path): Promise<StoredLock[]> {
    const value = await this.fs.getXAttr(path, LOCK_XATTR).catch((error) => {
      if (error instanceof NotFoundError) return null;
      throw error;
    });
    return value ? (JSON.parse(value) as StoredLock[]) : [];
  }

  async getLocks(path: Path): Promise<Lock[]> {
    const chain = await Promise.all(
      util.ancestors(path).map((p) => this.read(p)),
    );
    return chain.flatMap((locks, index) =>
      locks
        .filter(util.isActive)
        .filter((lock) => index === 0 || lock.depth === "infinity")
        .map(util.toLock),
    );
  }

  async lock(path: Path, request: LockRequest): Promise<Lock | null> {
    const existing = await this.getLocks(path);
    const conflicts =
      existing.some((lock) => lock.scope === "exclusive") ||
      (request.scope === "exclusive" && existing.length > 0);
    if (conflicts) return null;
    const created: StoredLock = {
      token: `urn:uuid:${crypto.randomUUID()}` as LockToken,
      scope: request.scope,
      depth: request.depth,
      expiresAt: util.expiry(request.timeout),
      ...(request.owner && {
        owner: serializeProperty({ element: request.owner }),
      }),
    };
    const own = (await this.read(path)).filter(util.isActive);
    await this.fs.setXAttr(path, LOCK_XATTR, JSON.stringify([...own, created]));
    return util.toLock(created);
  }

  async refresh(
    path: Path,
    token: LockToken,
    timeout?: Lock["timeout"],
  ): Promise<Lock | null> {
    for (const ancestor of util.ancestors(path)) {
      const locks = await this.read(ancestor);
      const lock = locks.find((lock) => lock.token === token);
      if (!lock) continue;
      if (ancestor !== path && lock.depth !== "infinity") continue;
      const updated = { ...lock, expiresAt: util.expiry(timeout) };
      locks[locks.indexOf(lock)] = updated;
      await this.fs.setXAttr(ancestor, LOCK_XATTR, JSON.stringify(locks));
      return util.toLock(updated);
    }
    return null;
  }

  async unlock(path: Path, token: LockToken): Promise<void> {
    const locks = await this.read(path);
    const remaining = locks.filter((lock) => lock.token !== token);
    if (remaining.length === locks.length)
      throw new HTTPException(400, { message: "Lock token does not match" });
    await this.fs.setXAttr(
      path,
      LOCK_XATTR,
      remaining.length ? JSON.stringify(remaining) : "",
    );
  }
}
