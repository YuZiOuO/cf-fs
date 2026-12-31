<div align="center">

<img src="../../.github/assets/icon.png" width="72" alt="cf-fs-desktop">

# cf-fs-desktop

Native desktop client for [cf-fs](https://github.com/YuZiOuO/cf-fs), built with Go and [mygo](https://github.com/egoist/mygo).

English · [简体中文](README.zh-CN.md)

[![Release](https://img.shields.io/github/v/release/YuZiOuO/cf-fs?style=flat-square&color=2F6FED)](https://github.com/YuZiOuO/cf-fs/releases/latest)
[![CI](https://img.shields.io/github/actions/workflow/status/YuZiOuO/cf-fs/ci-desktop.yml?style=flat-square)](https://github.com/YuZiOuO/cf-fs/actions/workflows/ci-desktop.yml)
[![Go](https://img.shields.io/github/go-mod/go-version/YuZiOuO/cf-fs?filename=packages/desktop/go.mod&style=flat-square)](go.mod)

<br>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="../../.github/assets/dark.png">
  <img alt="cf-fs-desktop" src="../../.github/assets/light.png" width="840">
</picture>

</div>

## Features

- **Instances & Storage** — Manage Cloudflare Worker instances, R2/S3/Azure mounts, custom domains, and mTLS certificates.
- **File Management** — Drag-and-drop uploads, batch actions, context menus, and expiring read-only share links.
- **Transfer Queue** — Grouped folder transfers with pause/resume, retry, and concurrency control.
- **Native & Fast** — Pure Go desktop UI (no Electron), light/dark themes, and English/Chinese support.

## Download

Grab the latest prebuilt binary for Windows, macOS, or Linux from [GitHub Releases](https://github.com/YuZiOuO/cf-fs/releases/latest).

## Build & Run

Requires [Go](https://go.dev) and [Bun](https://bun.sh). From the repository root:

```bash
bun install
bun --filter cf-fs build
bun --filter cf-fs-desktop gen
cd packages/desktop && go run .
```
