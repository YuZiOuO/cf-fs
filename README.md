<div align="center">
  <img src=".github/cf-fs-banner.png" alt="cf-fs · WebDAV / Cloudflare R2" width="960" />
  <p><a href="README.zh_CN.md">简体中文</a></p>
</div>

## cf-fs - A POSIX-style filesystem on Cloudflare
Free, high-bandwidth, and open-access—mount multiple object stores into a complete directory tree.

**Features**

- **Out of the box**: Runs on Cloudflare's free tier; go live in three commands with zero maintenance.
- **Multi-cloud**: Mount any Cloudflare R2 and S3-compatible object storage into one POSIX-style directory tree.
- **Full-throttle**: Smoothly transfer GiB-scale files over Cloudflare's free, high-bandwidth network.
- **Multi-protocol**: Includes a lightweight web UI alongside standard WebDAV, with client certificate signing for automatic mounting in Windows File Explorer.

> [!NOTE]
> **Live Demo**: [https://cf-fs.p1xel.ink](https://cf-fs.p1xel.ink) (Username: `public`, Password: `public`)

## Quick start

> [!TIP]
> Prefer a GUI? Use the native desktop client [cf-fs-desktop](https://github.com/YuZiOuO/cf-fs-desktop) directly—no CLI setup needed.

Install Bun first. The examples below use `bunx`:

```bash
bunx cf-fs login # Sign in to Cloudflare
bunx cf-fs deploy <tag> <username> <password> # Deploy an instance
bunx cf-fs mount r2 <tag> / # Create and mount a managed R2 bucket at /
```

To mount an S3-compatible storage backend:

```bash
bunx cf-fs mount s3 <tag> /s3 \
  --endpoint <url> \
  --bucket <name> \
  --access-key-id <id> \
  --access-key-secret <secret>
```

Use a unique `tag` for each instance. The username and password set during deployment are used to access the drive.

Run `bunx cf-fs --help` to see all available CLI commands and options.

> [!WARNING]
> Destroying an instance through the CLI permanently deletes its Worker,
> Durable Object metadata, and all managed R2 buckets along with **all data
> stored in them**.

## Architecture

- **Access layer**: WebDAV is powered by [Nephele](https://github.com/sciactive/nephele), working alongside the built-in web interface to translate client requests into filesystem operations.
- **Filesystem layer**: Provides unified POSIX-style path, directory, locking, and multi-mount semantics across all access protocols.
- **Storage driver layer**: The built-in driver stores file contents in R2 or S3-compatible object storage and manages metadata, locks, and the mount table via Durable Objects.

Because the core exposes a POSIX-style interface, you can plug in new access protocols or storage backends and mount multiple stores under the same directory tree. The package also exports a `cf-fs` TypeScript SDK for custom clients and automation workflows.
