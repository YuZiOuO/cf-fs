# cf-fs-desktop

A pure-Go (`CGO_ENABLED=0`), Kero-styled native desktop UI for `cf-fs`, built with [`github.com/egoist/mygo`](https://github.com/egoist/mygo).

## Dependencies

- `go.mod` manages Go dependencies.
- `package.json` manages the `cf-fs` sidecar version:
  - **Release / CI**: pin an npm version (e.g. `"cf-fs": "2.7.0"`).
  - **Local SDK dev**: point to your local checkout (`"cf-fs": "file:../cf-r2-webdav"`).

## Build & Run

```bash
# 1. Install cf-fs (automatically builds the embedded sidecar via `prepare`)
bun install

# 2. Run, test, or build with standard Go commands
go run .
go test ./...
go build .

# (Optional) Regenerate OpenAPI client after updating cf-fs
bun run gen
```

On Windows release builds, pass `-ldflags="-s -w -H=windowsgui"` to hide the console window.

## Architecture & Docs

- [UI Specification](docs/UI_SPEC.md)
- [Core Architecture](docs/ARCHITECTURE.md)
