import { createORPCClient } from "@orpc/client";
import { RPCLink } from "@orpc/client/fetch";
import type { RouterClient } from "@orpc/server";
import { useState } from "hono/jsx/dom";
import type { router as bashRouter } from "../bash";

const bash = createORPCClient<RouterClient<typeof bashRouter>>(
  new RPCLink({
    url: `${location.origin}/__cf_fs/bash`,
    headers: () => {
      const token = new URLSearchParams(location.search).get("token");
      return token ? { Authorization: `Bearer ${token}` } : {};
    },
  }),
);

export function MkdirButton({ onDone }: { onDone: () => Promise<void> }) {
  return (
    <button
      type="button"
      onClick={() => {
        const name = prompt("New folder name")?.trim();
        if (!name) return;
        void bash
          .mkdir({
            path: decodeURIComponent(new URL(name, location.href).pathname),
          })
          .then(onDone, (err: unknown) =>
            alert(err instanceof Error ? err.message : err),
          );
      }}
    >
      New folder
    </button>
  );
}

export function MoveButton({
  name,
  onDone,
}: {
  name: string;
  onDone: () => Promise<void>;
}) {
  return (
    <a
      href=""
      onClick={(e: Event) => {
        e.preventDefault();
        const dest = prompt("Move / rename to", name)?.trim();
        if (!dest || dest === name) return;
        void bash
          .mv({
            from: decodeURIComponent(location.pathname) + name,
            to: decodeURIComponent(new URL(dest, location.href).pathname),
          })
          .then(onDone, (err: unknown) =>
            alert(err instanceof Error ? err.message : err),
          );
      }}
    >
      mv
    </a>
  );
}

export function RemoveButton({
  name,
  directory,
  onDone,
}: {
  name: string;
  directory: boolean;
  onDone: () => Promise<void>;
}) {
  const [confirming, setConfirming] = useState(false);
  return (
    <a
      href=""
      style={confirming ? { color: "#c00" } : undefined}
      onBlur={() => setConfirming(false)}
      onClick={(e: Event) => {
        e.preventDefault();
        if (!confirming) {
          setConfirming(true);
          return;
        }
        setConfirming(false);
        void bash
          .rm({
            path: decodeURIComponent(location.pathname) + name,
            recursive: directory,
          })
          .then(onDone, (err: unknown) =>
            alert(err instanceof Error ? err.message : err),
          );
      }}
    >
      {confirming ? "rm?" : "rm"}
    </a>
  );
}
