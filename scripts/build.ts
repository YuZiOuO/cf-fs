declare const Bun: {
  build(options: {
    entrypoints: string[];
    target: "browser";
    minify: boolean;
  }): Promise<{ outputs: { hash: string; text(): Promise<string> }[] }>;
  write(path: string, data: string): Promise<number>;
};

const { outputs } = await Bun.build({
  entrypoints: ["src/apps/browser/browser.tsx"],
  target: "browser",
  minify: true,
});
await Bun.write(
  ".wrangler/browser.ts",
  `export const scriptPath = "/__cf_fs/browser-${outputs[0].hash}.js";\nexport default ${JSON.stringify(await outputs[0].text())};\n`,
);

export {};
