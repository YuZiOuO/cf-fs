import { Fragment, render, useState } from "hono/jsx/dom";
import { version } from "../../../package.json";
import { DownloadButton } from "./download";
import { UploadForm } from "./upload";

type Entry = {
  name: string;
  directory: boolean;
  size: number;
  modifiedTime: number;
};

const title = `Index of ${decodeURIComponent(location.pathname)}`;
function withToken(path: string) {
  const url = new URL(path, location.href);
  const token = new URLSearchParams(location.search).get("token");
  if (token) url.searchParams.set("token", token);
  return `${url.pathname}${url.search}`;
}

function Browser({ initialEntries }: { initialEntries: Entry[] }) {
  const [entries, setEntries] = useState(initialEntries);
  return (
    <>
      <h1>{title}</h1>
      <div id="browser">
        <UploadForm
          onUploaded={async () => {
            setEntries(
              (await (
                await fetch(location.href, {
                  headers: { Accept: "application/json" },
                })
              ).json()) as Entry[],
            );
          }}
        />
        <hr />
        <pre>
          <a href={withToken("../")}>../</a>
          {"\n"}
          {entries.map((entry) => {
            const width = 50;
            const characters = Array.from(entry.name);
            const truncated = characters.length > width;
            const slash =
              entry.directory && characters.length < width ? "/" : "";
            const [day, month, year, clock] = new Date(entry.modifiedTime)
              .toUTCString()
              .slice(5)
              .split(" ");
            const href = withToken(
              `${encodeURIComponent(entry.name).replace(
                /[!'()*]/g,
                (character) =>
                  `%${character.charCodeAt(0).toString(16).toUpperCase()}`,
              )}${entry.directory ? "/" : "?download"}`,
            );
            return (
              <Fragment key={`${entry.name}:${entry.modifiedTime}`}>
                {!entry.directory && (
                  <DownloadButton
                    href={href}
                    name={entry.name}
                    size={entry.size}
                  />
                )}
                <a href={href} data-size={entry.size}>
                  {truncated
                    ? `${characters.slice(0, width - 3).join("")}..>`
                    : `${entry.name}${slash}`}
                </a>
                {`${" ".repeat(truncated ? 0 : width - characters.length - slash.length)} ${day}-${month}-${year} ${clock.slice(0, 5)} ${(entry.directory ? "-" : String(entry.size)).padStart(19)}`}
                {"\n"}
              </Fragment>
            );
          })}
        </pre>
      </div>
      <hr />
      <footer>cf-fs v{version}</footer>
    </>
  );
}

document.title = title;
render(
  <Browser
    initialEntries={
      JSON.parse(document.getElementById("entries")!.textContent) as Entry[]
    }
  />,
  document.body,
);
