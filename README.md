<p align="right"><a href="README.zh_CN.md">简体中文</a></p>

<h1>
  <img src=".github/assets/icon.png" width="36" align="absmiddle" alt="cf-fs" />
  cf-fs: A POSIX-style filesystem on Cloudflare
</h1>

<p>
  <a href="https://github.com/YuZiOuO/cf-fs/releases/latest"><strong>Download</strong></a> ·
  <a href="https://github.com/YuZiOuO/cf-fs/releases/latest"><img src="https://img.shields.io/github/v/release/YuZiOuO/cf-fs?color=2F6FED" alt="Release" align="absmiddle" /></a>
</p>

Mount Cloudflare R2, S3-compatible stores, and Azure Blob Storage under a single directory tree. It runs on Cloudflare's free tier with zero maintenance and streams GiB-scale files at full bandwidth.

Use it from the native Go desktop app (Windows, macOS, Linux), the built-in Web UI, or any WebDAV client—and issue mTLS certificates to mount directly in Windows File Explorer.

A `bunx` CLI and TypeScript SDK are included for scripting, custom clients, and plugging in your own storage drivers or apps.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".github/assets/dark.png" />
    <img alt="cf-fs-desktop" src=".github/assets/light.png" width="780" />
  </picture>
</p>

> [!NOTE]
> **Live Demo**: [https://cf-fs.p1xel.ink](https://cf-fs.p1xel.ink) (Username: `public`, Password: `public`)

## Quick start

Grab the desktop app from [GitHub Releases](https://github.com/YuZiOuO/cf-fs/releases/latest) and run it.

<details>
<summary>Use the CLI</summary>

Requires Bun. Examples below use `bunx`:

```bash
# Sign in to Cloudflare
bunx cf-fs login

# Deploy an instance
bunx cf-fs deploy <tag> <username> <password>

# Mount storage (also supports s3 / azure; see bunx cf-fs mount --help)
bunx cf-fs mount r2 <tag> /
```

Each instance needs a unique `tag`; the username and password set on deploy are used to access the drive. Run `bunx cf-fs --help` for all commands.

> [!WARNING]
> Destroying an instance permanently deletes its Worker, Durable Object metadata, and all managed R2 buckets along with **all stored data**.

</details>

## Architecture

- **User space**: Clients and built-in apps operate on the filesystem through a common Shell layer.
- **VFS**: Exposes POSIX-style paths, directories, permissions, file locks, and multi-mount routing while keeping apps decoupled from storage backends.
- **Drivers**: SuperBlock manages inodes, directory entries, and metadata consistency; ObjectStore drivers handle raw object I/O.
