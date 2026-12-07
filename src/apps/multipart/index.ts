import { zValidator } from "@hono/zod-validator";
import { constants } from "node:fs";
import { basename, dirname, join } from "node:path/posix";
import { Hono } from "hono";
import { z } from "zod";
import { createFileSystem, EISDIR, ENOENT, ENOTDIR } from "../../fs";
import { decodePath } from "../../path";

const tempPrefix = ".cf-fs-upload-";
const sessionXAttr = "cf-fs-upload-session";

type UploadSession = { path: string; partSize: number };

const decodeTempFile = (id: string) => {
  const file = Buffer.from(id, "base64url").toString("utf8");
  return basename(file).startsWith(tempPrefix) ? file : null;
};

const multipart = new Hono<{ Bindings: CloudflareBindings }>()
  .post(
    "/",
    zValidator(
      "json",
      z.object({
        path: z.string(),
        partSize: z
          .int()
          .min(5 * 1024 * 1024)
          .max(64 * 1024 * 1024),
      }),
    ),
    async (c) => {
      const { path: rawPath, partSize } = c.req.valid("json");
      let path;
      try {
        path = decodePath(rawPath);
      } catch {
        return c.text("Invalid path", 400);
      }
      if (path === "/") return c.text("Invalid path", 400);

      const fs = createFileSystem(c.env).userOperations;
      const tempFile = join(
        dirname(path),
        `${tempPrefix}${crypto.randomUUID()}`,
      );
      try {
        await fs.splice(
          tempFile,
          new Response().body as ReadableStream<Uint8Array>,
          0,
          0,
          constants.O_TRUNC,
        );
      } catch (error) {
        if (error instanceof ENOENT || error instanceof ENOTDIR)
          return c.text("Path conflict", 409);
        throw error;
      }
      await fs.setXAttr(
        tempFile,
        sessionXAttr,
        JSON.stringify({ path, partSize }),
      );
      return c.json({ id: Buffer.from(tempFile).toString("base64url") });
    },
  )
  .put(
    "/:id/parts/:partNumber",
    zValidator(
      "param",
      z.object({
        id: z.string().min(1),
        partNumber: z.coerce.number().int().min(1),
      }),
    ),
    async (c) => {
      const { id, partNumber } = c.req.valid("param");
      const size = Number(c.req.header("Content-Length"));
      if (!Number.isSafeInteger(size) || size < 1 || !c.req.raw.body)
        return c.text("Invalid upload part", 400);

      const tempFile = decodeTempFile(id);
      if (!tempFile) return c.text("Upload not found", 404);
      const fs = createFileSystem(c.env).userOperations;
      let raw;
      try {
        raw = await fs.getXAttr(tempFile, sessionXAttr);
      } catch (error) {
        if (error instanceof ENOENT) return c.text("Upload not found", 404);
        throw error;
      }
      if (!raw) return c.text("Upload not found", 404);
      const session = JSON.parse(raw) as UploadSession;
      const offset = (partNumber - 1) * session.partSize;
      if (size > session.partSize || !Number.isSafeInteger(offset))
        return c.text("Invalid upload part", 400);
      try {
        await fs.splice(
          tempFile,
          c.req.raw.body as ReadableStream<Uint8Array>,
          size,
          offset,
          constants.O_DIRECT,
        );
      } catch (error) {
        if (error instanceof ENOENT) return c.text("Upload not found", 404);
        throw error;
      }
      return c.body(null, 204);
    },
  )
  .post("/:id/complete", async (c) => {
    const tempFile = decodeTempFile(c.req.param("id"));
    if (!tempFile) return c.text("Upload not found", 404);
    const fs = createFileSystem(c.env).userOperations;
    let raw;
    try {
      raw = await fs.getXAttr(tempFile, sessionXAttr);
    } catch (error) {
      if (error instanceof ENOENT) return c.text("Upload not found", 404);
      throw error;
    }
    if (!raw) return c.text("Upload not found", 404);
    const session = JSON.parse(raw) as { path: string };
    const file = await fs.stat(tempFile).catch((error) => {
      if (error instanceof ENOENT) return null;
      throw error;
    });
    if (!file || file.kind !== "file" || file.size === 0)
      return c.text("Upload has no parts", 409);
    let created = false;
    try {
      await fs.stat(session.path);
    } catch (error) {
      if (error instanceof ENOENT) created = true;
      else if (error instanceof ENOTDIR || error instanceof EISDIR)
        return c.text("Path conflict", 409);
      else throw error;
    }
    try {
      await fs.rename(tempFile, session.path);
    } catch (error) {
      if (
        error instanceof ENOENT ||
        error instanceof ENOTDIR ||
        error instanceof EISDIR
      )
        return c.text("Path conflict", 409);
      throw error;
    }
    return c.body(null, created ? 201 : 204);
  })
  .delete("/:id", async (c) => {
    const tempFile = decodeTempFile(c.req.param("id"));
    if (!tempFile) return c.body(null, 204);
    await createFileSystem(c.env)
      .userOperations.remove(tempFile)
      .catch((error) => {
        if (!(error instanceof ENOENT)) throw error;
      });
    return c.body(null, 204);
  });

export type MultipartAppType = typeof multipart;
export default multipart;
