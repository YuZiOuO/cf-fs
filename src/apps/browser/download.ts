import { downloadFileBrowser } from "ipull/dist/browser.js";

declare const document: {
  createElement(tagName: "button"): HTMLButtonElement;
  createElement(tagName: "a"): HTMLAnchorElement;
  querySelectorAll(selector: string): Iterable<HTMLAnchorElement>;
};

interface HTMLAnchorElement {
  href: string;
  download: string;
  textContent: string | null;
  dataset: { size?: string };
  click(): void;
  insertAdjacentElement(where: "beforebegin", element: unknown): void;
}
interface HTMLButtonElement {
  textContent: string | null;
  style: { cssText: string };
  disabled: boolean;
  onclick: ((event: MouseEvent) => void) | null;
}
interface MouseEvent {
  preventDefault(): void;
}

declare function addEventListener(
  type: "cf-fs:listing",
  listener: () => void,
): void;

const buttonStyle = `
  all: unset;
  color: #00e;
  cursor: pointer;
  text-decoration: underline;
  font: inherit;
  margin-right: 0.5em;
  display: inline-block;
  min-width: 4ch;
  text-align: right;
`.replace(/\s+/g, " ");

function initializeDownloads() {
  for (const link of document.querySelectorAll('a[href$="?download"]')) {
    const button = document.createElement("button");
    button.textContent = "fast";
    button.style.cssText = buttonStyle;

    const url = link.href;
    const fileName = decodeURIComponent(
      new URL(url).pathname.split("/").pop() || "download",
    );
    const size = Number(link.dataset.size || 0);

    let downloader: Awaited<ReturnType<typeof downloadFileBrowser>> | undefined;
    let paused = false;
    let progress = "fast";

    button.onclick = (event) => {
      event.preventDefault();
      if (downloader) {
        paused = !paused;
        button.textContent = paused ? "Resume" : progress;
        if (paused) {
          button.disabled = true;
          void downloader
            .pause()
            .catch(() => {
              paused = false;
              button.textContent = progress;
            })
            .finally(() => {
              button.disabled = false;
            });
        } else downloader.resume();
        return;
      }
      button.disabled = true;
      progress = "fast";
      void (async () => {
        try {
          downloader = await downloadFileBrowser({
            url,
            parallelStreams: 12,
            headers: {},
            acceptRangeIsKnown: true,
            defaultFetchDownloadInfo: { acceptRange: true, length: size },
          });
          downloader.on("progress", (s) => {
            progress = `${Math.floor(s.percentage)}%`;
            if (!paused) button.textContent = progress;
          });
          button.disabled = false;
          await downloader.download();
          const blobUrl = downloader.writeStream.resultAsBlobURL();
          const a = document.createElement("a");
          a.href = blobUrl;
          a.download = fileName;
          a.click();
        } catch (error) {
          button.textContent = "fail";
          throw error;
        } finally {
          button.disabled = true;
          await downloader?.close().catch(() => {});
          downloader = undefined;
          paused = false;
          button.disabled = false;
          if (button.textContent !== "fail") button.textContent = "fast";
        }
      })();
    };

    link.insertAdjacentElement("beforebegin", button);
  }
}

initializeDownloads();
addEventListener("cf-fs:listing", initializeDownloads);

export {};
