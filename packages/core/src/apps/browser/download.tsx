import {
  type DOMAttributes,
  useActionState,
  useEffect,
  useRef,
  useState,
} from "hono/jsx/dom";
import { downloadFileBrowser, DownloadStatus } from "ipull/dist/browser.js";

export function DownloadButton({
  href,
  name,
  size,
}: {
  href: string;
  name: string;
  size: number;
}) {
  const downloader = useRef<
    Awaited<ReturnType<typeof downloadFileBrowser>> | undefined
  >(undefined);
  const [progress, setProgress] = useState("fast");
  useEffect(
    () => () => {
      void downloader.current?.close().catch(() => {});
    },
    [],
  );

  const [, act, pending] = useActionState(async () => {
    try {
      if (downloader.current) {
        if (
          downloader.current.status.downloadStatus === DownloadStatus.Paused
        ) {
          downloader.current.resume();
          setProgress(`${Math.floor(downloader.current.status.percentage)}%`);
        } else {
          await downloader.current.pause();
          setProgress("Resume");
        }
        return;
      }
      setProgress("fast");
      const current = (downloader.current = await downloadFileBrowser({
        url: new URL(href, location.href).href,
        parallelStreams: 12,
        headers: {},
        acceptRangeIsKnown: true,
        defaultFetchDownloadInfo: { acceptRange: true, length: size },
      }));
      current.on("progress", ({ percentage }) => {
        if (current.status.downloadStatus !== DownloadStatus.Paused)
          setProgress(`${Math.floor(percentage)}%`);
      });
      void (async () => {
        try {
          await current.download();
          const anchor = document.createElement("a");
          anchor.href = current.writeStream.resultAsBlobURL();
          anchor.download = name;
          anchor.click();
          setProgress("fast");
        } catch {
          setProgress("fail");
        } finally {
          await current.close().catch(() => {});
          downloader.current = undefined;
        }
      })();
    } catch {
      setProgress("fail");
    }
  }, undefined);

  return (
    <button
      disabled={pending}
      onClick={act as DOMAttributes["onClick"]}
      style={{
        all: "unset",
        color: "#00e",
        cursor: "pointer",
        textDecoration: "underline",
        font: "inherit",
        marginRight: "0.5em",
        display: "inline-block",
        minWidth: "4ch",
        textAlign: "right",
      }}
    >
      {progress}
    </button>
  );
}
