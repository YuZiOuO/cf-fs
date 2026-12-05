import { constants } from "node:fs";
import { Hono, type Context } from "hono";
import {
  AlreadyExistsError,
  createFileSystem,
  IsDirectoryError,
  NotDirectoryError,
  NotFoundError,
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
        { in: { json: { path: string; partSize: number } } }
      >,
    ) => {
      let path: string;
      let partSize: number;
      try {
        const request = await c.req.json<{ path: string; partSize: number }>();
        path = decodePath(request.path);
        partSize = request.partSize;
      } catch {
        return c.text("Invalid path", 400);
      }
      if (path === "/") return c.text("Invalid path", 400);
      if (
        !Number.isSafeInteger(partSize) ||
        partSize < 5 * 1024 * 1024 ||
        partSize > 64 * 1024 * 1024
      )
        return c.text("Invalid part size", 400);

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
        JSON.stringify({ path, partSize }),
      );
      await fs.splice(
        `${directory}/file`,
        new Response().body as ReadableStream<Uint8Array>,
        0,
        0,
        constants.O_TRUNC,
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
      !c.req.raw.body
    )
      return c.text("Invalid upload part", 400);

    const directory = `${stagingDirectory}/${id}`;
    const fs = createFileSystem(c.env).userOperations;
    let raw: string | null;
    try {
      raw = await fs.getXAttr(directory, sessionXAttr);
    } catch (error) {
      if (error instanceof NotFoundError)
        return c.text("Upload not found", 404);
      throw error;
    }
    const session = JSON.parse(raw!) as { path: string; partSize: number };
    const offset = (partNumber - 1) * session.partSize;
    if (size > session.partSize || !Number.isSafeInteger(offset))
      return c.text("Invalid upload part", 400);
    try {
      await fs.splice(
        `${directory}/file`,
        c.req.raw.body as ReadableStream<Uint8Array>,
        size,
        offset,
        constants.O_DIRECT,
      );
    } catch (error) {
      if (error instanceof NotFoundError)
        return c.text("Upload not found", 404);
      throw error;
    }
    return c.body(null, 204);
  })
  .post("/:id/complete", async (c) => {
    const id = c.req.param("id");
    const directory = `${stagingDirectory}/${id}`;
    const fs = createFileSystem(c.env).userOperations;
    let raw: string | null;
    try {
      raw = await fs.getXAttr(directory, sessionXAttr);
    } catch (error) {
      if (error instanceof NotFoundError)
        return c.text("Upload not found", 404);
      throw error;
    }
    const session = JSON.parse(raw!) as { path: string };
    const file = await fs.stat(`${directory}/file`).catch((error) => {
      if (error instanceof NotFoundError) return null;
      throw error;
    });
    if (!file || file.kind !== "file" || file.size === 0)
      return c.text("Upload has no parts", 409);
    let created = false;
    try {
      await fs.stat(session.path);
    } catch (error) {
      if (error instanceof NotFoundError) created = true;
      else if (
        error instanceof NotDirectoryError ||
        error instanceof IsDirectoryError
      )
        return c.text("Path conflict", 409);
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
        return c.text("Path conflict", 409);
      throw error;
    }
    await fs.remove(directory).catch((error) => {
      if (!(error instanceof NotFoundError))
        console.warn("Upload cleanup failed", id, error);
    });
    return c.body(null, created ? 201 : 204);
  })
  .delete("/:id", async (c) => {
    const id = c.req.param("id");
    const fs = createFileSystem(c.env).userOperations;
    const directory = `${stagingDirectory}/${id}`;
    await fs.remove(`${directory}/file`).catch((error) => {
      if (!(error instanceof NotFoundError)) throw error;
    });
    await fs.remove(directory).catch((error) => {
      if (!(error instanceof NotFoundError)) throw error;
    });
    return c.body(null, 204);
  });

export type UploadAppType = typeof upload;
export default upload;
