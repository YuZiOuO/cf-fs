import { hc } from "hono/client";
import { useActionState, useEffect, useRef, useState } from "hono/jsx/dom";
import { defaultOptions, Upload } from "tus-js-client";
import type { UploadAppType } from "../upload";

const uploads = hc<UploadAppType>(location.origin, {
  headers: { "Tus-Resumable": "1.0.0" },
});
const parallelUploads = 6;

export function UploadForm({
  onUploaded,
}: {
  onUploaded: (signal: AbortSignal) => Promise<void>;
}) {
  const controller = useRef<AbortController>(null);
  const form = useRef<{ reset(): void }>(null);
  const [progress, setProgress] = useState("");
  useEffect(() => () => controller.current?.abort(), []);

  const [, submit, pending] = useActionState(
    async (_: void, data: FormData) => {
      const files = data.getAll("files") as File[];
      const { signal } = (controller.current = new AbortController());
      try {
        for (const file of files) {
          setProgress(`${file.name}: 0%`);
          const path = location.pathname + encodeURIComponent(file.name);
          const chunkSize = 16 * 1024 * 1024;
          const ends = Array.from({ length: parallelUploads }, (_, index) =>
            Math.min(
              file.size,
              (index + 1) *
                Math.ceil(file.size / parallelUploads / chunkSize) *
                chunkSize,
            ),
          );
          const completed = Promise.withResolvers<void>();
          const upload = new Upload(file, {
            endpoint: new URL("/", location.origin).href,
            // Match the storage part boundaries without buffering request bodies.
            chunkSize,
            parallelUploads: ends.length,
            parallelUploadBoundaries: ends.map((end, index) => ({
              start: ends[index - 1] ?? 0,
              end,
            })),
            onProgress(sent, total) {
              if (!signal.aborted)
                setProgress(
                  `${file.name}: ${total ? Math.floor((sent / total) * 100) : 100}%`,
                );
            },
            onError: completed.reject,
            onSuccess: () => completed.resolve(),
          });
          let resume = (await upload.findPreviousUploads()).find(
            (entry) => entry.metadata.path === path,
          );
          const cancel = () => completed.reject(signal.reason);
          try {
            signal.throwIfAborted();
            if (!resume) {
              const response = await uploads.session.$post(
                { json: { path, ends } },
                { init: { signal } },
              );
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
            upload.resumeFromPreviousUpload(resume);
            signal.throwIfAborted();
            signal.addEventListener("abort", cancel, { once: true });
            upload.start();
            await completed.promise;
            setProgress(`${file.name}: 100%`);
          } finally {
            signal.removeEventListener("abort", cancel);
            await upload.abort().catch(() => {});
            if (signal.aborted && resume) {
              const [partialUrl] = resume.parallelUploadUrls!;
              const [id] = new URL(partialUrl).pathname.slice(1).split("~");
              await Promise.allSettled([
                uploads.session[":id"].$delete(
                  { param: { id } },
                  { init: { signal: AbortSignal.timeout(5000) } },
                ),
                defaultOptions.urlStorage.removeUpload(resume.urlStorageKey),
              ]);
            }
          }
          await onUploaded(signal);
        }
        form.current!.reset();
        setProgress("");
      } catch {
        setProgress(signal.aborted ? "Cancelled" : "Upload failed");
      }
    },
    undefined,
  );

  return (
    <form id="upload" ref={form} action={submit}>
      <input
        type="file"
        name="files"
        aria-label="Files to upload"
        multiple
        required
      />{" "}
      <button
        type={pending ? "button" : "submit"}
        onClick={pending ? () => controller.current!.abort() : undefined}
      >
        {pending ? "Cancel" : "Upload"}
      </button>{" "}
      <output aria-live="polite">{progress}</output>
    </form>
  );
}
