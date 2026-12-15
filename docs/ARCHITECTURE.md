# cf-fs-desktop architecture

The desktop app runs the local `cf-fs rpc` sidecar and talks to its OpenAPI HTTP service. The sidecar owns Cloudflare authentication and Worker operations. The Go app owns the native window, local file dialogs, and streaming file transfers.

```mermaid
flowchart LR
    UI[internal/ui] --> Backend[internal/backend]
    Backend --> RPC[internal/rpc]
    RPC --> CF[cf-fs rpc process]
```

## Startup and shutdown

`main.go` starts the embedded sidecar before creating the window and closes it when the app exits. `internal/rpc.Sidecar` extracts the embedded binary to a cache directory, starts it with the `rpc` command, and reads the first stdout JSON line for the URL and bearer token. It keeps stdin open during the session; closing stdin lets the sidecar exit cleanly.

`internal/rpc/openapi.json` and `client_gen.go` come from the sidecar schema. `internal/rpc/generate.go` records the export and code generation commands.

## Backend and state

`internal/backend.Client` calls the generated client for auth, instances, mounts, domains, certificates, and shell file operations. It caches instances, file listings, mounts, certificates, and transfers. The UI reads those cached values during rendering, so rendering never waits for HTTP.

`internal/ui.App` holds selection, navigation, sorting, theme, connection status, and toast state. UI actions run RPC calls in goroutines. State and signal updates return to the MyGo event loop with `mygo.RunOnMain`.

The instance tag is its ID. File paths identify files in cached directory listings. Updating an instance calls `instances.deploy` with its existing tag because the OpenAPI service has no separate update operation.

## File transfers

Uploads use a native Open File dialog and stream multipart fields `tag`, `path`, and `file` to `/shell/upload` through `io.Pipe`. Downloads use a native Save File dialog and stream `/shell/download` into a temporary file in the destination directory, then rename it on success. Text previews request a range and cap the response at 256 KiB. Certificate issuance decodes the returned PFX and saves it through a native dialog.

## Tests

Backend and headless render tests use `httptest.NewServer` to serve RPC responses to the real backend implementation. A sidecar test starts the local process, calls `AuthStatus`, closes stdin, and checks its exit.
