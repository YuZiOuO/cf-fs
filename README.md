# cf-fs-desktop

Native desktop client for [cf-fs](https://github.com/YuZiOuO/cf-fs), built with Go and [mygo](https://github.com/egoist/mygo).

## Features

- Manage Cloudflare instances, R2/S3 mounts, custom domains, and mTLS certificates
- Browse, rename, copy, move, delete, and share files with expiring read-only links
- Grouped folder uploads and recursive folder downloads with pause/resume and concurrency control
- Light/dark theme and English/Chinese UI

## Build & Run

Requires Go and [Bun](https://bun.sh).

```bash
bun install      # installs cf-fs and builds the embedded gzip sidecar
go run .         # run locally
go build .       # build binary (Windows: go build -ldflags="-s -w -H=windowsgui" .)
```

Regenerate the RPC client after upgrading `cf-fs`:

```bash
bun run gen
```
