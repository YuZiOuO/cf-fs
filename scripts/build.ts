declare const Bun: {
  build(options: {
    entrypoints: string[];
    target: "browser";
    minify: boolean;
  }): Promise<{ outputs: { text(): Promise<string> }[] }>;
  write(path: string, data: string): Promise<number>;
};

const { outputs } = await Bun.build({
  entrypoints: ["src/apps/browser/upload.ts", "src/apps/browser/download.ts"],
  target: "browser",
  minify: true,
});
await Bun.write(
  ".wrangler/upload.ts",
  `export default ${JSON.stringify(await outputs[0].text())};\n`,
);
await Bun.write(
  ".wrangler/download.ts",
  `export default ${JSON.stringify(await outputs[1].text())};\n`,
);

export {};
