# cf-fs

[简体中文](README.zh_CN.md)

Deploy your own lightweight, extensible WebDAV cloud drive with one command.

`cf-fs` provides a POSIX-style filesystem on Cloudflare Workers, accessible
through WebDAV and a built-in browser interface.

The filesystem preserves consistency across concurrent requests, even when
different Worker instances handle them. Storage backends only need a few atomic
primitives to support this coordination. Writes to separate files can proceed
in parallel. Request-local metadata reuse and streaming keep routine I/O
overhead low.

## Deployment

Use the CLI to deploy and manage instances.

```bash
bunx cf-fs deploy <tag> <username> <password>
bunx cf-fs list
bunx cf-fs destroy <tag>
```

If credentials are missing, the CLI shows how to set `CLOUDFLARE_ACCOUNT_ID`
and `CLOUDFLARE_API_TOKEN`, including how to obtain them with Wrangler.
Use an account with a Workers subdomain and a token with write access to Workers
Scripts and R2 Storage.

Choose a unique tag for each instance. `list` prints each managed instance's tag
and Worker URL.
`destroy` permanently deletes the instance's Worker and dedicated R2 bucket,
including its contents.

## Architecture

- The access layer translates WebDAV and browser requests into filesystem operations.
- The filesystem layer gives both interfaces the same semantics for paths, directories, and files.
- The default storage backend uses R2 for file contents and Durable Objects for metadata and coordination.

The POSIX-style interface lets you plug in new access protocols and storage
backends.

Planned work includes expanding the management CLI and control plane and
supporting multiple storage mounts within one filesystem.

## Local development

Install dependencies with `bun install`, then set your local credentials in `.dev.vars`.

```text
USERNAME=your-username
PASSWORD=your-password
```

Run `bun run dev` to start the local Worker, or `bun run build` to generate the
CLI deployment artifacts in `dist/`. The project uses the
[Litmus](https://github.com/notroj/litmus) suite to check WebDAV compatibility.
