# `cf-fs-desktop` UI Specification (Kero Style)

## 1. Scope & Technical Constraints
- **Target directory**: `~/cf-fs-desktop`
- **Framework**: `github.com/egoist/mygo` (`v1.0.0-beta.4`, `ui` and `style` packages, pure Go, **no CGO**).
- **Go toolchain**: `go 1.27.3` (matching `mygo@v1.0.0-beta.4`).
- **Runtime**: The local `cf-fs rpc` sidecar supplies auth, instances, mounts, domains, certificates, and files through OpenAPI. The UI keeps network calls off the event loop.
- **Interaction**: Buttons, modals, breadcrumbs, filtering, file operations, theme switching, and sidebar collapse update the UI state.

---

## 2. Visual System & Design Tokens (Kero / Paper Aesthetic)

### 2.1 Color Palette
Support **Paper Light (Default)** and **Dark** themes, switchable live from the sidebar footer and Settings.

| Token | Paper Light | Dark | Usage |
| :--- | :--- | :--- | :--- |
| `Background` / Wash | `#F5F4F0` | `#161615` | Window chrome, sidebar background |
| `Workspace` / Base | `#FFFFFF` | `#1C1C1A` | Main right-hand file workspace |
| `Surface` (`raised`) | `#FFFFFF` | `#232320` | Cards, inputs, modals, transfer pill |
| `SurfaceHover` | `#ECEAE4` | `#2A2A27` | Hover row / ghost button hover |
| `SurfaceChosen` (`chosen`) | `#E8E6DF` | `#30302C` | Selected instance, selected file row |
| `Border` (Hairline) | `#E6E4DE` | `#2C2C29` | 1px dividers, card outlines |
| `BorderStrong` | `#D2CFC7` | `#3E3E39` | Focused inputs, active badges |
| `Text` | `#1C1B18` | `#EDECE8` | Primary labels, file names |
| `TextMuted` | `#6F6D66` | `#9A9890` | Secondary metadata, sizes, dates |
| `TextSubtle` | `#9E9B93` | `#6E6C65` | Placeholders, empty state hints |
| `Accent` | `#2F6FED` | `#4C8DFF` | Primary actions (`Deploy`, `Upload`), focus ring |
| `Danger` | `#D9383A` | `#EF5350` | `Destroy`, `Delete`, `Revoke` |
| `Success` | `#1F9D55` | `#34D399` | Active instance dot, completed transfers |
| `Warning` | `#D97706` | `#FBBF24` | Deploying/syncing status dot |

### 2.2 Semantic Host / Instance Dots
Small `6px` circular status indicators on instances:
- `ready`: Green (`Success`) or custom host accent (`teal`, `blue`, `purple`, `amber`)
- `deploying`: Amber (`Warning`)
- `error`: Red (`Danger`)

### 2.3 Elevation & Borders
- **`borderless`**: Sidebar unselected items, icon buttons at rest.
- **`chosen`**: Selected instance card and selected file rows (`6px` radius, `SurfaceChosen` fill).
- **`raised`**: Modals, floating transfer pill, storage mount cards (`1px` hairline `Border`, `8px–10px` radius, subtle shadow).
- **`menu`**: Context menus and dropdowns (`8px` radius, `1px` `Border`, deeper elevation shadow).

### 2.4 Typography & Spacing
- **UI Font**: System sans-serif (`13px` body, `12px` secondary/table metadata, `11px` section headers/badges, `16px–18px` modal/header titles).
- **Monospace**: For worker IDs (`cf-fs-8a3f...`), mount paths (`/s3`), URLs, and certificate IDs (`12px`).
- **Spacing**: `4px` base grid (`8px`, `12px`, `16px` standard paddings).

---

## 3. Window Chrome & Overall Layout

- **Default Window**: `980 × 640` (min `760 × 520`), title `"cf-fs"`.
- **Layout Structure**:
  1. **Top Titlebar (`38px` height)**:
     - Left: Sidebar collapse toggle button (`[◧]`), app title `cf-fs`.
     - Center-left: Interactive **Path Breadcrumb** showing `<selected-instance-tag> / dir1 / dir2` (clicking any segment navigates directly).
     - Right: Live **Filter** text input (`Filter files...`, filters current directory items in real time) + connection status pill (`Connected` / `Sign in` / `Connecting`).
  2. **Left Sidebar (`232px` width, collapsible with smooth transition)**:
     - **Header**: `INSTANCES` (uppercase `11px` muted) + `[+]` icon button (opens *Deploy New Instance* modal).
     - **Instance List (scrollable)**:
       - Each item (`44px` base height, `6px` radius): status dot + `tag` (primary) + subtitle (`2 mounts` or custom domain).
       - **Selected Instance Management Icon Bar**: Directly beneath the selected instance's title/subtitle inside the `chosen` card, display a compact horizontal row of 5 icon buttons (with tooltips):
         1. **Mounts** (storage/database icon): Opens *Mounts* modal.
         2. **Domains & mTLS** (globe/shield icon): Opens *Domains & mTLS* modal.
         3. **Access Info** (link/key icon): Opens *Access & WebDAV Info* modal.
         4. **Update / Redeploy** (refresh icon): Opens *Update Instance* modal.
         5. **Destroy** (trash icon, danger hover): Opens *Destroy Confirmation* modal.
     - **Footer (`40px` height, hairline top border)**:
       - Settings icon button (`[⚙]`) -> opens *Settings* modal.
       - Theme quick-toggle icon button (`[◐]`) -> toggles Paper Light / Dark.
       - Account badge showing the Cloudflare account ID or connection state.
  3. **Right Main Workspace (`flex: 1`, 100% dedicated to Files)**:
     - **File Toolbar (`40px` height)**:
       - Left: `[+ Folder]` button, `[Upload]` button (opens a native file dialog), and when items are selected: contextual batch bar (`N selected`, `Download`, `Move`, `Delete`).
       - Right: Sort selector (`Name`, `Size`, `Modified`) + Refresh button.
     - **File List / Table**:
       - Sticky column header (`Name`, `Size`, `Modified`).
       - Row height `34px`, `6px` radius on hover/selection.
       - Directories first, sorted by active sort key.
       - If a directory corresponds to a mount point (e.g. `/`, `/s3`), render a subtle `10px` pill badge (`R2` or `S3`) next to its name.
       - Interactions:
         - Single click selects row (`Cmd/Ctrl` or checkbox toggles multi-select).
         - Double click on directory navigates into it; double click on file opens a capped text preview. Download opens a native Save File dialog.
         - Inline/context actions (`Rename`, `Move to...`, `Copy WebDAV URL`, `Delete`).
     - **Empty Directory State**: Centered minimal icon + `"This folder is empty"` + `[+ Folder]` / `[Upload]` buttons.

---

## 4. Modals & Floating Overlays

1. **Deploy / Update Instance Modal (`400px` wide)**
   - Fields: `Tag` (disabled when updating), `Username`, `Password` (placeholder `"Leave blank to keep existing"` when updating).
   - Submit deploys or updates the instance through the sidecar and shows a toast.
2. **Mounts Modal (`480px` wide)**
   - Lists current instance mounts (`path`, `R2`/`S3` badge, `bucket`/`endpoint`).
   - `[Unmount]` button calls the sidecar and refreshes the mount list.
   - Inline or sub-tab form to **Mount R2** (`path`, `name` suffix with live bucket preview) or **Mount S3** (`path`, `endpoint`, `bucket`, `accessKeyId`, `accessKeySecret`, `region`).
3. **Domains & mTLS Modal (`500px` wide)**
   - Attach custom domain input (`hostname`) + `[Attach]` button.
   - List of attached domains with `[Detach]` and `[Issue .pfx Certificate]` buttons.
   - Certificate list per domain (`certificateId`, `expiresOn`, `[Revoke]`). Issuing returns a PFX and opens a native Save File dialog.
4. **Access Info Modal (`420px` wide)**
   - Displays Worker URL (`https://...workers.dev`), Custom Domain URL (if any), and WebDAV mount instructions with `[Copy]` buttons.
5. **Destroy Instance Confirmation Modal (`360px` wide)**
   - Explicit warning naming the instance `tag` + `[Cancel]` / `[Destroy]` (danger).
6. **Settings Modal (`460px` wide)**
   - Searchable or grouped sections:
     - **Appearance**: Paper Light / Dark selector.
     - **Account**: Cloudflare Account ID, OAuth status, and sign-in/sign-out action.
     - **Files**: Default sort order, show hidden files toggle.
7. **Floating Transfers Pill & Popover (Bottom-Right)**
   - Visible when active/recent transfers exist.
   - Clicking expands a `320px` wide `raised` popover above the pill with progress bars and `[Clear Completed]`.
   - Upload and download progress reflects bytes streamed through the local RPC sidecar.

---

## 5. Package & Code Organization in `~/cf-fs-desktop`
- `go.mod` (`module cf-fs-desktop`, `go 1.27.3`, `require github.com/egoist/mygo v1.0.0-beta.4`)
- `main.go` — app bootstrap, window creation (`mygo.App.WhenReady`, `mygo.NewWindow`, `mygo.App.Run`).
- `internal/ui/` holds UI state, and `internal/backend/` owns cached snapshots, tested through an HTTP test server.
- `internal/ui/` — modular Kero-styled UI components:
  - `theme.go` (Paper Light & Dark `ui.Theme` definitions + semantic tokens)
  - `app.go` (root layout: titlebar + collapsible sidebar + workspace + overlays/toasts)
  - `sidebar.go` (instances list + 5-icon management bar + footer)
  - `files.go` (toolbar, breadcrumb, file table, context actions, empty state)
  - `modals.go` (Deploy/Update, Mounts, Domains & mTLS, Access Info, Destroy, Settings, New Folder, Rename, Preview)
  - `transfers.go` (floating pill + expandable transfer queue)
