import { $ } from "bun";

const out = "internal/rpc/bin/cf-fs-rpc";
await $`bun build --compile --minify node_modules/cf-fs/scripts/main.ts --outfile ${out}`;
const bin = process.platform === "win32" ? `${out}.exe` : out;
await Bun.write(`${bin}.gz`, Bun.gzipSync(await Bun.file(bin).bytes()));
