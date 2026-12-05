import { hc } from "hono/client";
import type { UploadAppType } from "../upload";

declare const document: {
  querySelector(selector: "#upload"): EventTarget;
  querySelector(selector: "input[type=file]"): { files: Iterable<File> };
  querySelector(selector: "#upload button"): { textContent: string };
  querySelector(selector: "#upload output"): { textContent: string };
};
declare const location: { pathname: string; reload(): void };

const form = document.querySelector("#upload");
const input = document.querySelector("input[type=file]");
const button = document.querySelector("#upload button");
const progress = document.querySelector("#upload output");
const uploads = hc<UploadAppType>("/__cf_fs/uploads");
const partSize = 16 * 1024 * 1024;
const concurrency = 6;
let controller: AbortController | null = null;

form.addEventListener("submit", (event) => {
  event.preventDefault();
  if (controller) {
    controller.abort();
    return;
  }
  const { signal } = (controller = new AbortController());
  button.textContent = "Cancel";
  void (async () => {
    try {
      for (const file of input.files) {
        const path = location.pathname + encodeURIComponent(file.name);
        progress.textContent = `${file.name}: 0%`;
        if (file.size === 0) {
          const res = await fetch(path, { method: "PUT", body: file, signal });
          if (!res.ok)
            throw new Error(`HTTP ${res.status}: ${await res.text()}`);
          progress.textContent = `${file.name}: 100%`;
          continue;
        }

        const created = await uploads.index.$post(
          { json: { path, partSize } },
          { init: { signal } },
        );
        if (!created.ok)
          throw new Error(`HTTP ${created.status}: ${await created.text()}`);
        const { id } = await created.json();
        try {
          let next = 0;
          let uploaded = 0;
          const partCount = Math.ceil(file.size / partSize);
          await Promise.all(
            Array.from(
              { length: Math.min(concurrency, partCount) },
              async () => {
                while (next < partCount) {
                  const partNumber = ++next;
                  const part = file.slice(
                    (partNumber - 1) * partSize,
                    partNumber * partSize,
                  );
                  const res = await uploads[":id"].parts[":partNumber"].$put(
                    { param: { id, partNumber: String(partNumber) } },
                    { init: { body: part, signal } },
                  );
                  if (!res.ok)
                    throw new Error(`HTTP ${res.status}: ${await res.text()}`);
                  uploaded += part.size;
                  if (!signal.aborted)
                    progress.textContent = `${file.name}: ${Math.floor((uploaded / file.size) * 100)}%`;
                }
              },
            ),
          );
          const done = await uploads[":id"].complete.$post(
            { param: { id } },
            { init: { signal } },
          );
          if (!done.ok)
            throw new Error(`HTTP ${done.status}: ${await done.text()}`);
        } catch (error) {
          await uploads[":id"].$delete({ param: { id } }).catch(() => {});
          throw error;
        }
      }
      location.reload();
    } catch (error) {
      if (signal.aborted) {
        progress.textContent = "Cancelled";
        return;
      }
      progress.textContent = "Upload failed";
      throw error;
    } finally {
      controller = null;
      button.textContent = "Upload";
    }
  })();
});
