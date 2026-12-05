<div align="center">
  <img src=".github/cf-fs-banner.png" alt="cf-fs · WebDAV / Cloudflare R2" width="960" />
  <p><strong>A lightweight, extensible WebDAV drive with large-file support, deployed for free in one command.</strong></p>
  <p><a href="README.zh_CN.md">简体中文</a></p>
</div>

`cf-fs` is a POSIX-style filesystem for Cloudflare Workers. Access your files
with a WebDAV client or manage them through the built-in web interface.

- **Concurrent requests** — Worker instances can handle requests in parallel while the filesystem maintains eventual consistency.
- **Large files** — Zero-copy streaming and concurrent chunked uploads support files up to 156 GiB, bypassing Workers' 100 MB request body and 128 MB memory limits.
- **Pluggable storage** — Add a backend by implementing a handful of atomic operations.
- **One-command deployment** — Use the CLI to deploy a ready-to-use drive on Cloudflare's free tier with the included R2 and Durable Objects backend.

> [!NOTE]
> **Live Demo**: [https://cf-fs.p1xel.ink](https://cf-fs.p1xel.ink) (Username: `public`, Password: `public`)

## Quick start

Install Bun first. The examples below use `bunx`.

```bash
bunx cf-fs login # Sign in to Cloudflare
bunx cf-fs deploy <tag> <username> <password> # Deploy a new instance
bunx cf-fs list # List instance details
bunx cf-fs destroy <tag> # Delete an instance
bunx cf-fs logout # Sign out
```

Use a unique tag for each instance. The username and password you set during
deployment are the credentials you’ll use to access the drive.

> [!WARNING]
> `destroy` permanently deletes the instance’s Worker, its R2 bucket, and **all
> data in that bucket**.

## Storage and extensions

The WebDAV server is powered by [Nephele](https://github.com/sciactive/nephele).

The default backend stores file contents in R2 and uses Durable Objects for
metadata and coordination.

The filesystem API supports additional access protocols and storage backends.
Each backend needs only a few atomic primitives.

Planned work includes more CLI and control-plane features and support for
mounting multiple backends in one filesystem.

## Custom domains and client certificates

```bash
bunx cf-fs domain attach <hostname> <tag> # Attach a custom domain
bunx cf-fs domain detach <hostname> # Detach a custom domain
bunx cf-fs domain sign <hostname> # Issue a client certificate
bunx cf-fs domain unsign <hostname> <cert-id> # Revoke a client certificate
bunx cf-fs domain certs <hostname> # List active client certificates
```

## Local development

Install dependencies with `bun install`, then set your local credentials in `.dev.vars`.

```text
USERNAME=your-username
PASSWORD=your-password
```

Run `bun run dev` to start the Worker locally. `bun run build` builds the CLI
deployment bundle in `dist/`. We use [Litmus](https://github.com/notroj/litmus)
to check WebDAV compatibility.

## Benchmarks

The test used the default backend with 18 files across four directories.
All timings are in milliseconds.

```mermaid
flowchart LR
    client["Beijing CERNET"] --> proxy["Alibaba Cloud Tokyo<br/>Self-hosted Hysteria 2 proxy"]
    proxy --> edge["Cloudflare ingress (NRT)"]
    edge --> bucket["R2 bucket (APAC)"]
```

### Sequential requests

| Operation                  | Time to headers p50 | Time to headers p95 | End-to-end p50 | End-to-end p95 |
| -------------------------- | ------------------: | ------------------: | -------------: | -------------: |
| HEAD (nested file)         |                 170 |                 213 |            170 |            213 |
| GET (1 MiB)                |                 144 |                 159 |            221 |            239 |
| Range GET (4 KiB of 1 MiB) |                 103 |                 328 |            103 |            328 |
| PROPFIND, Depth 1, 13 files |                  81 |                 219 |             81 |            219 |
| PUT overwrite (4 KiB)      |                 215 |                 419 |            215 |            419 |
| PUT overwrite (1 MiB)      |                 394 |                 737 |            394 |            737 |

### Concurrent overwrites

Each batch ran four PUTs in parallel.

| Target     | Payload per request | Batch times (ms)   |
| ---------- | ------------------: | -----------------: |
| Four files |          3.25–4 KiB |           411, 408 |
| Same file  |          3.25–4 KiB |                947 |
| Four files |       832–1,024 KiB |    643, 873, 1,022 |
| Same file  |       832–1,024 KiB | 1,578, 1,347, 2,179 |

### Durable Object timings

| Operation                       | Samples | p50 | p95 |
| ------------------------------- | ------: | --: | --: |
| Load the inode snapshot         |      78 |   3 |  10 |
| Metadata CAS                    |      28 |  10 |  10 |
| Try to acquire an inode lock    |      73 |   9 |  15 |
| Release an inode lock           |      30 |   9 |  10 |
