import { spawn } from "node:child_process";
import { once } from "node:events";
import { rm } from "node:fs/promises";
import { createServer } from "vite";

Object.assign(process.env, {
  USERNAME: "test",
  PASSWORD: "test",
  SIGNING_KEY: "litmus",
});

await rm(".cloudflare/state", { recursive: true, force: true });
const server = await createServer({ server: { host: "127.0.0.1", port: 0 } });

try {
  await server.listen();
  const url = server.resolvedUrls!.local[0];
  const res = await fetch(`${url}__cf_fs/shell/mount`, {
    method: "POST",
    headers: {
      Authorization: `Basic ${btoa("test:test")}`,
      "Content-Type": "application/json",
    },
    body: JSON.stringify({
      json: { path: "/", config: { type: "r2", binding: "BUCKET" } },
    }),
  });
  if (!res.ok) throw new Error(`Mount failed: ${res.status}`);

  const proc = spawn("litmus", [url, "test", "test"], { stdio: "inherit" });
  const [code] = (await once(proc, "close")) as [number | null];
  process.exitCode = code ?? 1;
} finally {
  await server.close();
  await rm(".cloudflare/state", { recursive: true, force: true });
}
