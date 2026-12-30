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
  ],
  server: { cors: false },
  resolve: {
    alias: {
      "@aws-sdk/xml-builder": "@aws-sdk/xml-builder/dist-cjs/index.js",
    },
  },
  environments: {
    ssr: {
      resolve: {
        mainFields: ["browser", "module", "main"],
      },
      optimizeDeps: {
        rolldownOptions: {
          resolve: {
            aliasFields: [["browser"]],
          },
        },
      },
    },
  },
  build: {
    minify: true,
    rolldownOptions: {
      output: {
        codeSplitting: false,
      },
    },
  },
});
