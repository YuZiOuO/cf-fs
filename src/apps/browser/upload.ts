import { hc } from "hono/client";
import { defaultOptions, Upload } from "tus-js-client";
import type { UploadAppType } from "../upload";

declare const document: {
  querySelector(selector: "#upload"): EventTarget;
  querySelector(selector: "input[type=file]"): { files: Iterable<File> };
  querySelector(selector: "#upload button"): { textContent: string };
  querySelector(selector: "#upload output"): { textContent: string };
  querySelector(selector: "pre"): { replaceWith(node: unknown): void } | null;
};
declare class DOMParser {
  parseFromString(
    value: string,
    type: "text/html",
  ): { querySelector(selector: "pre"): unknown };
}
declare const location: { origin: string; pathname: string; reload(): void };
declare function dispatchEvent(event: Event): boolean;

const input = document.querySelector("input[type=file]");
const button = document.querySelector("#upload button");
const progress = document.querySelector("#upload output");
const uploads = hc<UploadAppType>(location.origin, {
  headers: { "Tus-Resumable": "1.0.0" },
});
const parallelUploads = 6;
let controller: AbortController | undefined;

document.querySelector("#upload").addEventListener("submit", async (event) => {
  event.preventDefault();
  if (controller) {
    controller.abort();
    return;
  }
  const { signal } = (controller = new AbortController());
  button.textContent = "Cancel";
  try {
    for (const file of input.files) {
      progress.textContent = `${file.name}: 0%`;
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
          if (!signal.aborted && controller?.signal === signal)
            progress.textContent = `${file.name}: ${total ? Math.floor((sent / total) * 100) : 100}%`;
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
        progress.textContent = `${file.name}: 100%`;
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
      const listing = await fetch(location.pathname, { signal });
      if (listing.ok) {
        const next = new DOMParser()
          .parseFromString(await listing.text(), "text/html")
          .querySelector("pre");
        if (next) {
          document.querySelector("pre")?.replaceWith(next);
          dispatchEvent(new Event("cf-fs:listing"));
        }
      }
    }
    location.reload();
  } catch {
    progress.textContent = signal.aborted ? "Cancelled" : "Upload failed";
  } finally {
    controller = undefined;
    button.textContent = "Upload";
  }
});
