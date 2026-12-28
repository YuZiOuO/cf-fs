<div align="center">

<img src=".github/assets/icon.png" width="72" alt="cf-fs-desktop">

# cf-fs-desktop

[cf-fs](https://github.com/YuZiOuO/cf-fs) 的原生桌面客户端，基于 Go 与 [mygo](https://github.com/egoist/mygo) 构建。

[English](README.md) · 简体中文

[![Release](https://img.shields.io/github/v/release/YuZiOuO/cf-fs-desktop?style=flat-square&color=2F6FED)](https://github.com/YuZiOuO/cf-fs-desktop/releases/latest)
[![CI](https://img.shields.io/github/actions/workflow/status/YuZiOuO/cf-fs-desktop/ci.yml?style=flat-square)](https://github.com/YuZiOuO/cf-fs-desktop/actions/workflows/ci.yml)
[![Go](https://img.shields.io/github/go-mod/go-version/YuZiOuO/cf-fs-desktop?style=flat-square)](go.mod)

<br>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/assets/dark.png">
  <img alt="cf-fs-desktop" src=".github/assets/light.png" width="840">
</picture>

</div>

## 特性

- **实例与存储** — 管理 Cloudflare Worker 实例、R2/S3 挂载、自定义域名与 mTLS 证书。
- **文件管理** — 支持拖放上传、批量操作、右键菜单与限时只读分享。
- **传输队列** — 文件夹分组传输，支持暂停/继续、失败重试与并发控制。
- **原生轻量** — 纯 Go 原生界面（无 Electron），支持明暗主题与中英文切换。

## 下载

前往 [GitHub Releases](https://github.com/YuZiOuO/cf-fs-desktop/releases/latest) 下载 Windows、macOS 或 Linux 预编译版本。

## 本地构建

需要安装 [Go](https://go.dev) 与 [Bun](https://bun.sh)。

```bash
bun install      # 安装 cf-fs 并构建内置 sidecar
go run .         # 本地运行
go build .       # 编译二进制（Windows: go build -ldflags="-s -w -H=windowsgui" .）
```

升级 `cf-fs` 后重新生成 RPC 客户端：

```bash
bun run gen
```
