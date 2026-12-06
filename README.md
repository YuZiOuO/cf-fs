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
bunx cf-fs deploy <tag> <username> <password> # Deploy an instance
bunx cf-fs mount r2 <tag> / # Create and mount a managed R2 bucket at /
```

Optionally, mount an S3-compatible bucket (missing mount directories are created automatically):

```bash
bunx cf-fs mount s3 <tag> /s3 \
  --endpoint <url> \
  --bucket <name> \
  --access-key-id <id> \
  --access-key-secret <secret>
```

Use a unique tag for each instance. The username and password you set during
deployment are the credentials you'll use to access the drive.

Beyond initial setup, the CLI also manages instance lifecycles, mounts and
unmounts R2 or S3 storage backends, binds custom domains, and issues or revokes
mTLS client certificates. Run `bunx cf-fs --help` to explore available options.

> [!WARNING]
> Destroying an instance through the CLI permanently deletes its Worker,
> Durable Object metadata, and all managed R2 buckets along with **all data
> stored in them**.

## Storage and extensions

The WebDAV server is powered by [Nephele](https://github.com/sciactive/nephele).

The built-in driver stores file contents in R2 or S3-compatible object storage
and uses Durable Objects for metadata, locking, and mount management.

The filesystem API supports additional access protocols and storage backends.
Each backend needs only a few atomic primitives, and multiple backends can be
mounted into a single POSIX-style directory tree.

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

Measured on a live multi-mount instance with both managed Cloudflare R2 and
Alibaba Cloud OSS (`oss-ap-northeast-1`, Tokyo) mounted under the same VFS
(10 warm keep-alive samples per operation; all timings in milliseconds).

```mermaid
flowchart LR
    client["Client"] --> cernet["Beijing CERNET"]
    cernet --> proxy["Self-hosted Hysteria 2 proxy<br/>100 Mbps up/down"]
    proxy --> aliyun["Alibaba Cloud Tokyo"]
    aliyun --> edge["Cloudflare ingress (NRT)"]
    edge --> r2["R2 bucket (APAC)"]
    edge --> oss["Alibaba Cloud OSS (Tokyo)"]
```

### Sequential requests (p50 / p95 ms)

| Operation                  | R2 TTFB   | OSS TTFB  | R2 E2E    | OSS E2E   |
| -------------------------- | --------: | --------: | --------: | --------: |
| HEAD (nested file)         | 130 / 161 | 195 / 386 | 130 / 161 | 195 / 386 |
| GET (1 MiB)                | 241 / 259 | 150 / 168 | 321 / 338 | 227 / 458 |
| Range GET (4 KiB of 1 MiB) | 210 / 346 | 123 / 146 | 210 / 346 | 124 / 146 |
| PROPFIND (Depth 1)         | 125 / 158 | 125 / 133 | 125 / 158 | 125 / 133 |
| PUT overwrite (4 KiB)      | 532 / 1,038 | 288 / 452 | 532 / 1,038 | 288 / 452 |
| PUT overwrite (1 MiB)      | 777 / 1,320 | 401 / 475 | 777 / 1,320 | 401 / 475 |

### Large files

Three samples per operation. The Hysteria 2 proxy caps the link at 100 Mbps
(about 12 MiB/s), so throughput here is bounded by the client path, not by the
backends. Multipart uploads send 10 MiB as two parallel 5 MiB parts.

| Operation                  | R2 p50   | R2 MiB/s | OSS p50  | OSS MiB/s |
| -------------------------- | -------: | -------: | -------: | --------: |
| PUT (6 MiB)                | 1,366 ms |     4.39 | 1,022 ms |      5.87 |
| GET (6 MiB)                | 1,132 ms |     5.30 |   766 ms |      7.83 |
| Multipart upload (10 MiB)  | 2,006 ms |     4.99 | 1,511 ms |      6.62 |

### Concurrent overwrites

Each batch ran four PUTs in parallel; three batches per case (batch time in ms).

| Target     | Payload | R2                     | OSS                    |
| ---------- | ------: | ---------------------: | ---------------------: |
| Four files |   4 KiB |         897, 739, 464  |         934, 413, 308  |
| Same file  |   4 KiB |  3,938, 4,834, 4,867   |  2,855, 4,781, 4,732   |
| Four files |   1 MiB |      1,329, 998, 1,003 |       1,172, 691, 687  |
| Same file  |   1 MiB |  6,323, 6,378, 5,501   |  4,241, 5,104, 5,080   |

Writes to the same file are serialized by the inode lock, while writes to
different files run in parallel.
