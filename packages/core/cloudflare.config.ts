import { bindings, defineConfig, exports } from "cf/config";
import * as entrypoint from "./src/index" with { type: "cf-worker" };

export default defineConfig({
  worker: {
    name: "cf-fs",
    entrypoint,
    compatibilityDate: "2026-07-27",
    compatibilityFlags: ["nodejs_compat"],
    placement: { mode: "smart" },
    exports: {
      DurableObjectSuperBlockState: exports.durableObject({
        storage: "sqlite",
      }),
      LockManager: exports.durableObject({ storage: "sqlite" }),
      MountManager: exports.durableObject({ storage: "sqlite" }),
    },
    env: {
      BUCKET: bindings.r2({ name: "webdav" }),
      CF_ACCOUNT_ID: bindings.text(""),
      SIGNING_KEY: bindings.secret(),
      USERNAME: bindings.secret(),
      PASSWORD: bindings.secret(),
    },
  },
});
