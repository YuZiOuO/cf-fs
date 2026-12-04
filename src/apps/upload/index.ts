import { setTimeout } from "node:timers/promises";
import { Hono, type Context } from "hono";
import { HTTPException } from "hono/http-exception";
import {
  AlreadyExistsError,
  createFileSystem,
  IsDirectoryError,
  NotDirectoryError,
  NotFoundError,
  type VirtualFileSystem,
} from "../../fs";
import { decodePath } from "../../path";

const stagingDirectory = "/.cf-fs-upload-caches";
const sessionXAttr = "cf-fs-upload-session";

const upload = new Hono<{ Bindings: CloudflareBindings }>()
  .post(
    "/",
    async (
      c: Context<
        { Bindings: CloudflareBindings },
        "/",
        { in: { json: { path: string } } }
      >,
    ) => {
      let path: string;
      try {
        path = decodePath((await c.req.json<{ path: string }>()).path);
      } catch {
        return c.text("Invalid path", 400);
      }
      if (path === "/") return c.text("Invalid path", 400);

      const fs = createFileSystem(c.env).userOperations;
      await fs.mkdir(stagingDirectory).catch((error) => {
        if (!(error instanceof AlreadyExistsError)) throw error;
      });
      const id = crypto.randomUUID();
      const directory = `${stagingDirectory}/${id}`;
      await fs.mkdir(directory);
      await fs.setXAttr(
        directory,
        sessionXAttr,
        JSON.stringify({ path, nextPart: 1 }),
      );
      return c.json({ id });
    },
  )
  .put("/:id/parts/:partNumber", async (c) => {
    const id = c.req.param("id");
    const partNumber = Number(c.req.param("partNumber"));
    const size = Number(c.req.header("Content-Length"));
    if (
      !Number.isSafeInteger(partNumber) ||
      partNumber < 1 ||
      !Number.isSafeInteger(size) ||
      size < 1 ||
      size > 64 * 1024 * 1024 ||
      !c.req.raw.body
    )
      return c.text("Invalid upload part", 400);

    const deadline = Date.now() + 120_000;
    const directory = `${stagingDirectory}/${id}`;
    let wait = 100;
    while (true) {
      const raw = await createFileSystem(c.env)
        .userOperations.getXAttr(directory, sessionXAttr)
        .catch((error) => {
          if (error instanceof NotFoundError)
            throw new HTTPException(404, { message: `upload ${id}` });
          throw error;
        });
      const { nextPart } = JSON.parse(raw!) as { nextPart: number };
      if (partNumber < nextPart)
        return c.text("Upload parts must be sequential", 409);
      if (partNumber === nextPart) {
        const written = await withSession(
          c.env,
          id,
          async (session, dir, { userOperations: fs }) => {
            if (partNumber < session.nextPart)
              throw new HTTPException(409, {
                message: "Upload parts must be sequential",
              });
            if (partNumber > session.nextPart) return false;
            await fs.splice(
              `${dir}/file`,
              c.req.raw.body! as ReadableStream<Uint8Array>,
              size,
              partNumber === 1 ? "w" : "a",
            );
            await fs.setXAttr(
              dir,
              sessionXAttr,
              JSON.stringify({ ...session, nextPart: partNumber + 1 }),
            );
            return true;
          },
        );
        if (written) return c.body(null, 204);
      }
      if (Date.now() >= deadline)
        return c.text("Upload parts must be sequential", 409);
      await setTimeout(wait);
      wait = Math.min(wait * 2, 1000);
    }
  })
  .post("/:id/complete", async (c) => {
    const id = c.req.param("id");
    const created = await withSession(
      c.env,
      id,
      async (session, directory, { userOperations: fs }) => {
        if (session.nextPart === 1)
          throw new HTTPException(409, { message: "Upload has no parts" });
        let created = false;
        try {
          await fs.stat(session.path);
        } catch (error) {
          if (error instanceof NotFoundError) created = true;
          else if (
            error instanceof NotDirectoryError ||
            error instanceof IsDirectoryError
          )
            throw new HTTPException(409, { message: error.message });
          else throw error;
        }
        try {
          await fs.rename(`${directory}/file`, session.path);
        } catch (error) {
          if (
            error instanceof NotFoundError ||
            error instanceof NotDirectoryError ||
            error instanceof IsDirectoryError
          )
            throw new HTTPException(409, { message: error.message });
          throw error;
        }
        return created;
      },
    );
    await createFileSystem(c.env)
      .userOperations.remove(`${stagingDirectory}/${id}`)
      .catch((error) => {
        if (!(error instanceof NotFoundError))
          console.warn("Upload cleanup failed", id, error);
      });
    return c.body(null, created ? 201 : 204);
  })
  .delete("/:id", async (c) => {
    const id = c.req.param("id");
    try {
      await withSession(
        c.env,
        id,
        async (_session, directory, { userOperations: fs }) => {
          await fs.remove(`${directory}/file`).catch((error) => {
            if (!(error instanceof NotFoundError)) throw error;
          });
        },
      );
      await createFileSystem(c.env)
        .userOperations.remove(`${stagingDirectory}/${id}`)
        .catch((error) => {
          if (!(error instanceof NotFoundError))
            console.warn("Upload cleanup failed", id, error);
        });
    } catch (error) {
      if (!(error instanceof HTTPException && error.status === 404))
        throw error;
    }
    return c.body(null, 204);
  });

export type UploadAppType = typeof upload;
export default upload;

async function withSession<T>(
  env: CloudflareBindings,
  id: string,
  action: (
    session: { path: string; nextPart: number },
    directory: string,
    vfs: VirtualFileSystem,
  ) => Promise<T>,
) {
  const directory = `${stagingDirectory}/${id}`;
  const locks = createFileSystem(env).userOperations;
  const token = await locks.flock(directory).catch((error) => {
    if (error instanceof NotFoundError)
      throw new HTTPException(404, { message: `upload ${id}` });
    throw error;
  });
  try {
    // flock resolves the inode before waiting; take a fresh snapshot after acquisition.
    const vfs = createFileSystem(env);
    const session = JSON.parse(
      (await vfs.userOperations
        .getXAttr(directory, sessionXAttr)
        .catch((error) => {
          if (error instanceof NotFoundError)
            throw new HTTPException(404, { message: `upload ${id}` });
          throw error;
        }))!,
    ) as { path: string; nextPart: number };
    return await action(session, directory, vfs);
  } finally {
    await locks
      .funlock(token)
      .catch((error) => console.warn("Upload unlock failed", id, error));
  }
}
