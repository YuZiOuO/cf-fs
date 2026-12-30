import { cloudflare } from "@cloudflare/vite-plugin";
import { createHash } from "node:crypto";
import { build, defineConfig, type Rolldown } from "vite";

export default defineConfig({
  plugins: [
    {
      name: "cf-fs-browser-bundle",
      resolveId(id) {
        if (id === "virtual:browser") return "\0virtual:browser";
      },
      async load(id) {
        if (id !== "\0virtual:browser") return;
        const {
          output: [{ code }],
        } = (await build({
          configFile: false,
          build: {
            write: false,
            rolldownOptions: { input: "src/apps/browser/browser.tsx" },
          },
        })) as Rolldown.RolldownOutput;
        const hash = createHash("sha256")
          .update(code)
          .digest("hex")
          .slice(0, 16);
        return `export const scriptPath = "/__cf_fs/browser-${hash}.js";\nexport default ${JSON.stringify(code)};\n`;
      },
    },
    cloudflare(),
    {
      name: "cf-fs-ssr-conditions",
      configResolved(config) {
        const ssr = config.environments.ssr?.resolve;
        if (ssr?.conditions)
          ssr.conditions = ssr.conditions.filter((c) => c !== "browser");
      },
    },
  ],
  server: { cors: false },
  build: {
    minify: true,
    rolldownOptions: {
      output: {
        codeSplitting: false,
      },
    },
  },
});
