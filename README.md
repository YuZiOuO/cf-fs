# cf-fs

[简体中文](README.zh_CN.md)

`cf-fs` is a file storage service for Cloudflare Workers built around
filesystem semantics. WebDAV and the browser interface are access layers over
the same filesystem implementation.

File contents are stored in Cloudflare R2, while coordination and metadata are
managed by Cloudflare Durable Objects.

## Architecture

The implementation is split into three layers:

- Access layers translate WebDAV and browser requests into filesystem operations.
- The filesystem layer owns paths, resources, directories, and file operations.
- The storage layer keeps metadata in Durable Objects and file contents behind
  an object-store interface, currently backed by R2.

This separation allows additional access protocols and storage backends without
duplicating filesystem semantics.

## Status

- [x] [RFC 4918](https://www.rfc-editor.org/rfc/rfc4918) — WebDAV Class 1 and Class 2
- [x] [RFC 6578](https://www.rfc-editor.org/rfc/rfc6578) — Collection Synchronization
- [x] [RFC 4331](https://www.rfc-editor.org/rfc/rfc4331) — WebDAV Quota and Size Properties
- [x] [RFC 5689](https://www.rfc-editor.org/rfc/rfc5689) — Extended MKCOL
- [ ] Atomic consistency and failure recovery across WebDAV request handling and filesystem mutations

Compatibility is validated with the [Apache Litmus](https://github.com/notroj/litmus)
WebDAV compatibility test suite. Passing Litmus does not imply complete
conformance with the listed RFCs.

## Deployment

Set `CLOUDFLARE_ACCOUNT_ID` and `CLOUDFLARE_API_TOKEN` for an account with a
Workers subdomain. The token needs write access to Workers Scripts and R2 Storage.

```bash
bunx cf-fs deploy <tag> <username> <password>
bunx cf-fs list
bunx cf-fs destroy <tag>
```

Choose a unique tag for each instance. `destroy` permanently deletes the Worker
and its dedicated R2 bucket, including its contents.

Run `bun run build` to build `dist/index.js` from a local checkout.

For local development, set these variables in `.dev.vars`:

```text
USERNAME=your-username
PASSWORD=your-password
```
