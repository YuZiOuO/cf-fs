import { $ } from "bun";

const target = process.argv[2];
const win = target ? target.includes("windows") : process.platform === "win32";
const bin = `internal/rpc/bin/cf-fs-rpc${win ? ".exe" : ""}`;
await $`bun build --compile --minify ${target ? ["--target", target] : []} node_modules/cf-fs/scripts/main.ts --outfile ${bin}`;
await Bun.write(
  `${bin}.zst`,
  Bun.zstdCompressSync(await Bun.file(bin).bytes(), { level: 19 }),
);
