<div align="center">
  <img src=".github/cf-fs-banner.png" alt="cf-fs · WebDAV / Cloudflare R2" width="960" />
  <p><a href="README.zh_CN.md">简体中文</a></p>
</div>

## cf-fs - A POSIX-style filesystem on Cloudflare
Free, high-bandwidth, and open-access—mount multiple object stores into a complete directory tree.

**Features**

- **Out of the box**: Runs on Cloudflare's free tier; use the native desktop app or go live in three CLI commands with zero maintenance.
- **Multi-cloud**: Mount Cloudflare R2, S3-compatible storage, and Azure Blob Storage into one POSIX-style directory tree.
- **Full-throttle**: Smoothly transfer GiB-scale files over Cloudflare's free, high-bandwidth network.
- **Multi-client**: Ships with a native Go desktop client, a lightweight web UI, and standard WebDAV (with client certificate signing for automatic mounting in Windows File Explorer).

> [!NOTE]
> **Live Demo**: [https://cf-fs.p1xel.ink](https://cf-fs.p1xel.ink) (Username: `public`, Password: `public`)

## Quick start

Download the native desktop client for Windows, macOS, or Linux from [GitHub Releases](https://github.com/YuZiOuO/cf-fs/releases/latest) (built with pure Go, no Electron) to manage instances, mounts, custom domains, transfers, and share links graphically. See [packages/desktop](packages/desktop) for local build instructions.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/assets/dark.png">
  <img alt="cf-fs-desktop" src=".github/assets/light.png" width="840">
</picture>

<details>
<summary>Use the CLI</summary>

Install Bun first. The examples below use `bunx`:

```bash
bunx cf-fs login # Sign in to Cloudflare
bunx cf-fs deploy <tag> <username> <password> # Deploy an instance
bunx cf-fs mount r2 <tag> / # Create and mount a managed R2 bucket at /
```

You can also mount S3-compatible storage or Azure Blob Storage (run `bunx cf-fs mount --help` for full options):

```bash
bunx cf-fs mount s3 <tag> /s3 --endpoint <url> --bucket <name> --access-key-id <id> --access-key-secret <secret>
bunx cf-fs mount azure <tag> /azure --connection-string <string> --container <name>
```

Use a unique `tag` for each instance. The username and password set during deployment are used to access the drive. Run `bunx cf-fs --help` for all commands.

> [!WARNING]
> Destroying an instance permanently deletes its Worker, Durable Object metadata, and all managed R2 buckets along with **all data stored in them**.

</details>

## Architecture

- **Access layer**: WebDAV is powered by [Nephele](https://github.com/sciactive/nephele), working alongside the built-in web interface and native desktop client to translate requests into filesystem operations.
- **Filesystem layer**: Provides unified POSIX-style path, directory, locking, and multi-mount semantics across all access protocols.
- **Storage driver layer**: Built-in drivers store file contents in R2, S3-compatible storage, or Azure Blob Storage and manage metadata, locks, and the mount table via Durable Objects.

Because the core exposes a POSIX-style interface, you can plug in new access protocols or storage backends and mount multiple stores under the same directory tree. The package also exports a `cf-fs` TypeScript SDK for custom clients and automation workflows.
