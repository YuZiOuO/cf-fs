import { hc } from "hono/client";
import { useEffect, useRef, useState } from "hono/jsx/dom";
import { defaultOptions, Upload } from "tus-js-client";
import type { UploadAppType } from "../upload";

const token = new URLSearchParams(location.search).get("token");
const headers: Record<string, string> = token
  ? { Authorization: `Bearer ${token}` }
  : {};
const uploads = hc<UploadAppType>(location.origin, {
  headers: { "Tus-Resumable": "1.0.0", ...headers },
});
const parallelUploads = 6;

export function UploadForm({
  onUploaded,
}: {
  onUploaded: () => Promise<void>;
}) {
  const form = useRef<HTMLFormElement>(null);
  const current = useRef<{
    start: Upload["start"];
    cancel: () => Promise<void>;
  }>(null);
  const [status, setStatus] = useState<
    "idle" | "uploading" | "failed" | "cancelling"
  >("idle");
  const [progress, setProgress] = useState("");
  useEffect(
    () => () => {
      const task = current.current;
      current.current = null;
      void task?.cancel();
    },
    [],
  );

  async function start(files: File[]) {
    if (!files.length) {
      current.current = null;
      form.current!.reset();
      setStatus("idle");
      setProgress("");
      return;
    }
    setStatus("uploading");
    const [file, ...remaining] = files;
    setProgress(`${file.name}: 0%`);
    const path = location.pathname + encodeURIComponent(file.name);
    const chunkSize = 16 * 1024 * 1024;
    const count = Math.min(
      parallelUploads,
      Math.max(2, Math.ceil(file.size / chunkSize)),
    );
    const ends = Array.from({ length: count }, (_, index) =>
      Math.min(
        file.size,
        (index + 1) * Math.ceil(file.size / count / chunkSize) * chunkSize,
      ),
    );
    const upload = new Upload(file, {
      endpoint: new URL("/", location.origin).href,
      headers,
      // Match the storage part boundaries without buffering request bodies.
      chunkSize,
      parallelUploads: ends.length,
      parallelUploadBoundaries: ends.map((end, index) => ({
        start: ends[index - 1] ?? 0,
        end,
      })),
      onProgress(sent, total) {
        if (current.current === task)
          setProgress(
            `${file.name}: ${total ? Math.floor((sent / total) * 100) : 100}%`,
          );
      },
      onError: () => {
        void fail();
      },
      onSuccess() {
        setProgress(`${file.name}: 100%`);
        void onUploaded()
          .then(() => {
            if (current.current === task) return start(remaining);
          })
          .catch(fail);
      },
    });
    const session = (async () => {
      let resume = (await upload.findPreviousUploads()).find(
        (entry) => entry.metadata.path === path,
      );
      if (!resume) {
        const response = await uploads.session.$post({
          json: { path, ends },
        });
        if (!response.ok) throw new Error("Upload creation failed");
        resume = {
          size: file.size,
          metadata: { path },
          creationTime: new Date().toISOString(),
          uploadUrl: null,
          urlStorageKey: "",
          ...(await response.json()),
        };
        resume.urlStorageKey = await defaultOptions.urlStorage.addUpload(
          await defaultOptions.fingerprint(file, upload.options),
          resume,
        );
      }
      return resume;
    })();
    const task = (current.current = {
      start() {
        setStatus("uploading");
        upload.start();
      },
      async cancel() {
        await upload.abort().catch(() => {});
        const resume = await session.catch(() => null);
        if (!resume) return;
        const [partialUrl] = resume.parallelUploadUrls!;
        const [id] = new URL(partialUrl).pathname.slice(1).split("~");
        await Promise.allSettled([
          uploads.session[":id"].$delete(
            { param: { id } },
            { init: { signal: AbortSignal.timeout(5000) } },
          ),
          defaultOptions.urlStorage.removeUpload(resume.urlStorageKey),
        ]);
      },
    });
    async function fail() {
      await upload.abort().catch(() => {});
      if (current.current === task) {
        setStatus("failed");
        setProgress("Upload failed");
      }
    }
    try {
      upload.resumeFromPreviousUpload(await session);
      if (current.current === task) upload.start();
    } catch {
      await fail();
      task.start = () => {
        void start(files);
      };
    }
  }

  async function cancel() {
    const task = current.current;
    current.current = null;
    setStatus("cancelling");
    await task?.cancel();
    setStatus("idle");
    setProgress("Cancelled");
  }

  const pending = status === "uploading" || status === "cancelling";
  return (
    <form
      id="upload"
      ref={form}
      style={{ display: "inline" }}
      onSubmit={(event: Event) => {
        event.preventDefault();
        if (current.current) current.current.start();
        else void start(new FormData(form.current!).getAll("files") as File[]);
      }}
    >
      <input
        type="file"
        name="files"
        aria-label="Files to upload"
        multiple
        required
        disabled={status !== "idle"}
      />{" "}
      {!pending && (
        <>
          <button type="submit">
            {status === "failed" ? "Resume" : "Upload"}
          </button>{" "}
        </>
      )}
      {status !== "idle" && (
        <>
          <button
            type="button"
            onClick={cancel}
            disabled={status === "cancelling"}
          >
            Cancel
          </button>{" "}
        </>
      )}
      <output aria-live="polite">{progress}</output>
    </form>
  );
}
