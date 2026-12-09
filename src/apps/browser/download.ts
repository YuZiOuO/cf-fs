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
  onclick: ((event: MouseEvent) => void) | null;
}
interface MouseEvent {
  preventDefault(): void;
}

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

for (const link of document.querySelectorAll('a[href$="?download"]')) {
  const button = document.createElement("button");
  button.textContent = "fast";
  button.style.cssText = buttonStyle;

  const url = link.href;
  const fileName = decodeURIComponent(
    new URL(url).pathname.split("/").pop() || "download",
  );
  const size = Number(link.dataset.size || 0);

  let controller: AbortController | null = null;

  button.onclick = (event) => {
    event.preventDefault();
    if (controller) {
      controller.abort();
      return;
    }
    const { signal } = (controller = new AbortController());
    void (async () => {
      try {
        const downloader = await downloadFileBrowser({
          url,
          parallelStreams: 12,
          headers: {},
          acceptRangeIsKnown: true,
          defaultFetchDownloadInfo: { acceptRange: true, length: size },
        });
        if (signal.aborted) {
          await downloader.close();
          return;
        }
        signal.addEventListener(
          "abort",
          () => void downloader.close().catch(() => {}),
          { once: true },
        );
        downloader.on("progress", (s) => {
          button.textContent = `${Math.floor(s.percentage)}%`;
        });
        await downloader.download();
        if (signal.aborted) return;
        const blobUrl = downloader.writeStream.resultAsBlobURL();
        const a = document.createElement("a");
        a.href = blobUrl;
        a.download = fileName;
        a.click();
      } catch (error) {
        if (signal.aborted) {
          button.textContent = "fast";
        } else {
          button.textContent = "fail";
          throw error;
        }
      } finally {
        controller = null;
        if (button.textContent !== "fail") button.textContent = "fast";
      }
    })();
  };

  link.insertAdjacentElement("beforebegin", button);
}

export {};
