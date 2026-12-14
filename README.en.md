<div align="center">
  <img src="build/icon-preview.png" alt="HexShell Icon" width="112" height="112" />
  <h1>HexShell</h1>
  <p>
    <a href="README.md">简体中文</a> | <strong>English</strong>
  </p>
  <p>
    <a href="https://github.com/x1376646336/hexshell/actions/workflows/ci.yml"><img src="https://github.com/x1376646336/hexshell/actions/workflows/ci.yml/badge.svg" alt="CI" /></a>
    <a href="https://github.com/x1376646336/hexshell/releases"><img src="https://img.shields.io/github/v/release/x1376646336/hexshell?display_name=tag" alt="Release" /></a>
    <a href="LICENSE"><img src="https://img.shields.io/badge/License-Apache_2.0-blue.svg" alt="License: Apache-2.0" /></a>
    <img src="https://img.shields.io/badge/macOS-13%2B-111827?logo=apple&logoColor=white" alt="macOS 13+" />
  </p>
</div>

A lightweight native SSH / SFTP operations workbench for macOS. Manage servers, run multi-pane terminals, tail remote logs, transfer files, manage SSH tunnels, and deploy JAR services in one window.

- **Version**: 0.2.0
- **Platform**: macOS 13+
- **Bundle Size**: ~12 MB packaged (reuses native system WKWebView — no bundled browser engine)
- **Scope**: Focused on SSH terminal & SFTP operations (covers the Shell / SSH workflow of HexHub; intentionally excludes database clients, SQL editors, and user/account systems)

All screenshots are rendered directly from the live desktop Vue UI through an isolated preview bridge using RFC 5737 documentation IP addresses (`192.0.2.x`). No real hosts, usernames, or credentials are exposed. See [Interface Design Notes](docs/web-craft-interface.md) for visual and responsive details.

## Table of Contents

1. [Features](#features)
2. [Screenshots](#screenshots)
3. [Installation & Configuration](#installation--configuration)
4. [Development, Testing & Build](#development-testing--build)

---

## Features

### Connection & Asset Management

The sidebar organizes hosts into **Quick Connect** and custom categories. Quick Connect surfaces the 4 most recently used hosts (ordered by `lastUsedAt`, falling back to `updatedAt`). Remaining hosts are grouped by custom category first, then by environment (`Prod` / `Test` / `Dev` / `Auto` / `Uncategorized`). The search bar filters by name, hostname, IP, note, category, and environment in real time and can be focused anytime via `⌘K`.

Each connection editor is split into five tabs:

| Tab | Contents |
| --- | --- |
| General | Name, environment, category, host, port, username, authentication |
| Tunnels | Local / Remote / Local SOCKS5 / Remote SOCKS5 forwarding with auto-start and per-rule toggle |
| Proxy | None, HTTP, HTTPS, SOCKS5, or SSH jump host (with dedicated bastion private key & passphrase) |
| Env Vars | Environment variables injected into the remote shell upon login (e.g. `LANG=zh_CN.UTF-8`) |
| Advanced | Terminal type, charset, keepalive, timeout, startup command, working directory, SFTP, session logging, pure terminal mode |

Supported authentication methods: Password, Private Key, `ssh-agent`, None, plus keyboard-interactive / OTP prompt dialogs. Private key passphrases, proxy passwords, and jump-host passphrases are stored independently. **Test Connection** verifies reachability, authentication, and host-key fingerprint before saving without opening a full terminal.

Additional asset capabilities:

- Auto-detecting import from HexShell JSON, CSV, or OpenSSH `config`
- Export connection profiles (without keychain secrets), multi-select batch edit, and batch delete
- Launch ephemeral sessions from Mingyu (DAS-Security) bastion host portal (see [Launching from Mingyu](#launching-from-mingyu))

### Terminal & Ops Safeguards

- **High-Performance Terminal**: Powered by xterm.js 6 (WebGL, Search, Fit, and Unicode 11 addons), defaulting to `xterm-256color`, with PTY size sync, configurable scrollback, overlay scrollbar, and a floating scroll-to-bottom pill
- **Multi-Tab & Split Panes**: Horizontal and vertical splits (each pane is an independent SSH session), tab & pane context menus, and collapsible sidebar focus mode (automatically collapses on narrow windows when sessions are active)
- **Production Visual Cues & Dangerous-Command Guard**:
  - Connections tagged **PROD** display distinct red badges, sidebar cues, and a top-bar warning accent when active; active recording (with live `MM:SS` timer), multi-session broadcast count, and SFTP Root status stay pinned in the toolbar as high-contrast status pills
  - Executing/pasting high-risk commands in a **PROD** session — or broadcasting them to production/multiple sessions (e.g., `rm -rf`, `reboot`/`shutdown`, `mkfs`/`dd`, `iptables -F`, `docker rm/system prune`, `kubectl delete`, `DROP`/`TRUNCATE`) — triggers an explicit two-step confirmation guard
- **Automatic Reconnect & Tunnel Recovery**: On unexpected disconnects, individual panes automatically reconnect with exponential backoff (1s up to 30s) and restore previously running port-forwarding tunnels once recovered. Reconnect pauses immediately on auth/host-key errors or manual close/disconnect
- **Quick Commands & Input Broadcast**: Searchable quick-command popover supporting `{{param}}` templates with remembered parameter values; input broadcast and batch command execution across checked panes
- **Privacy-Aware Command History**: Isolated per asset; picking a history item fills the input line without auto-executing. Sensitive inputs (password/passphrase/OTP prompts, full-screen TUI apps like `vim`/`top`/`less`, and leading-space commands) are skipped automatically
- **Highlighting, Encoding & Directory Sync**: Built-in rules highlight errors, warnings, success markers, URLs, IPs, and file paths (custom rules override defaults when saved); per-asset or global two-way charset transcoding; OSC 7 current-directory tracking for SFTP; Pure Terminal mode disables local shortcut interception for bastions and network appliances

### Remote Files, Live Log Tail & Deployment

When SFTP is enabled, a dockable file panel opens beside the terminal upon connection:

- **Navigation & Filtering**: Hybrid clickable breadcrumb bar (click empty space or edit icon to type a path directly), instant directory filename filter, sortable columns (natural name sort, size, modified time with directories pinned first), list/grid view toggle, and optional file-type column
- **File Operations**: Upload, download, mkdir, rename, inline text editor (with in-file search), visual & octal permission editor, image preview, and remote archive extraction (`ZIP`, `TAR`, `7Z`, `RAR`, and single-file compressed formats)
- **Live Remote Log Tail**: Right-click logs or text files and choose **Tail Log** to stream incremental remote updates with pause/resume, auto-scroll, keyword filtering, error highlighting, clear, and one-click handoff to the inline editor
- **Fast Transfers**:
  - Drag-and-drop upload: drop on the SFTP panel or Transfer Center to upload to the panel directory; drop on the terminal to upload to the shell's current directory
  - Paste upload: copy files in Finder and press `⌘V` inside the SFTP panel
  - Files ≥ 2 MiB use 1 MiB chunked 4-worker parallel transfers, automatically falling back to single-stream transfer if any chunk fails
  - Dedicated **Transfer Center** glass modal with live progress, cancellation, direction filters, and sync history
- **Advanced Ops Workflows**:
  - **SFTP-SUDO**: Elevates the remote SFTP subsystem via `sudo -S` and verifies elevation with a live directory listing
  - **Cross-Server Copy**: Right-click **Copy to Server** to relay files through the local machine to another open session without configuring server-to-server `scp` trust
  - **JAR Quick Deploy**: Right-click a `.jar` to probe existing packages and running Java processes, adopt startup arguments, upload, and restart the service

Live bottom telemetry continuously samples remote upload/download bandwidth, CPU load, memory (used/total), disk usage, and uptime. Expand **Details** for a Bento metrics drawer with real-time sparklines and threshold warning cues.

### Security Model

- In-process Wails IPC between Go and Vue — the app opens no local HTTP management port
- Passwords, private key passphrases, proxy passwords, and jump-host passphrases are stored exclusively in the **macOS Keychain** (service `hexshell`, accounts `assetID`, `assetID:proxy`, `assetID:jump`) and never written to JSON
- If the Keychain is unavailable, saving fails fast rather than falling back to plaintext JSON
- Host-key verification is enabled by default: first-time hosts are recorded and announced; changed host keys are rejected until explicitly re-trusted in **Test Connection**. HexShell writes to its own `known_hosts` while reading existing trust entries from `~/.ssh/known_hosts`
- Ephemeral sessions launched from external bastions are never saved to the asset list or Keychain

---

## Screenshots

HexShell ships with dual **Liquid Glass / Titanium Obsidian** themes: a full-width translucent title bar holds branding, sidebar toggle, session tabs, and session actions, while floating glass surfaces frame the asset sidebar, terminal stage, dockable SFTP panel, and bottom telemetry rail with smooth light/dark viewport transitions.

### Workspace Home (Light / Dark)

When no session is open, the home view highlights the 4 most recent connections, asset summaries, quick actions, and one-click theme switching.

![Light Workspace Home](docs/screenshots/web-craft-home-light.png)

![Dark Workspace Home](docs/screenshots/web-craft-home-dark.png)

### Active Session (Terminal, SFTP Panel & Telemetry)

Connected sessions pair the terminal with a resizable SFTP dock, real-time bottom host telemetry, and an expandable Bento metrics drawer.

![Light Session: Terminal & SFTP Panel](docs/screenshots/web-craft-session.png)

![Dark Session: Titanium Obsidian & Bento Telemetry Drawer](docs/screenshots/web-craft-session-dark.png)

### Quick Commands & Command History

Quick commands open from the top toolbar with live search and `{{param}}` prompts; per-asset command history fills the terminal prompt without auto-executing.

![Quick Command Popover](docs/screenshots/web-craft-quickcmd.png)

![Command History](docs/screenshots/web-craft-history.png)

### Connection Editor & Preferences

Both the connection editor and global preferences use a two-column layout with grouped navigation and live appearance previews.

![Connection Editor](docs/screenshots/web-craft-connection.png)

![Application Settings](docs/screenshots/web-craft-settings.png)

### Minimum Window Layout (1024 × 640)

At minimum window dimensions, the tab strip scrolls cleanly while keeping core toolbar actions, terminal output, and SFTP unobstructed.

![Compact Workspace Home](docs/screenshots/web-craft-compact.png)

![Compact Session View](docs/screenshots/web-craft-session-compact.png)

---

## Installation & Configuration

### Installing & First Launch

1. Copy `hexshell.app` into `/Applications`.
2. On first launch, right-click the app and select **Open** (local builds use ad-hoc signing, so double-clicking triggers macOS Gatekeeper).
3. Connecting to a new host records its fingerprint in HexShell's `known_hosts` and notifies you.

Installed executable path:

```text
/Applications/hexshell.app/Contents/MacOS/hexshell
```

When built from source, the binary resides at `build/bin/hexshell.app/Contents/MacOS/hexshell`. External integrations must point to the binary inside the bundle rather than the `.app` directory itself.

### Creating a Connection

1. Click **New Connection** in the sidebar or `+` in the top bar.
2. Fill in name, host, port, username, and authentication under **General**.
3. Configure tunnels, proxy/jump host, environment variables, and advanced options as needed.
4. Click **Test Connection** to verify connectivity and host fingerprint, then click **Save**.

Environment labels drive grouping and visual cues (`None`, `Auto`, `Dev`, `Test`, `Prod`; **Prod** enables dangerous-command confirmation and prominent visual warnings). Custom categories can be created from the sidebar and assigned to any asset.

Authentication options:

| Method | Usage |
| --- | --- |
| Password | Standard password auth; stored in macOS Keychain |
| Private Key | Local private key file; optional passphrase stored separately in Keychain |
| `ssh-agent` | Uses keys already loaded in the local `ssh-agent` |
| None | For servers requiring no auth; displays an explicit risk warning |

Common **Advanced** options:

- **Enable SFTP**: Automatically opens the SFTP panel when connected
- **Session Recording**: Continuously records terminal output into the configured log directory
- **Startup Command / Working Directory**: Automatically runs a command or `cd`s after login
- **SFTP as Root**: Operates remote files via `sudo`
- **Heartbeat / Timeout**: Leave at `0` to inherit global defaults

> Note: X11 forwarding, lrzsz, and trzsz toggles appear as disabled placeholders and are not currently implemented.

### Tunnels, Proxies & Jump Hosts

Tunnel rules are stored per asset and take effect immediately after saving:

| Type | Behavior |
| --- | --- |
| Local | Forwards local `bind:port` to a remote target (e.g. `127.0.0.1:3306` → `10.20.30.40:3306`) |
| Remote | Listens on the remote host and forwards back to local or internal targets |
| Local SOCKS5 | Opens a local SOCKS5 proxy routing traffic over the SSH connection |
| Remote SOCKS5 | Opens a SOCKS5 proxy on the remote host |

Each tunnel can be enabled, disabled, or set to **Auto-Start**. Tunnels running before an unexpected disconnect are restored automatically after auto-reconnect.

For hosts unreachable directly, configure the **Proxy** tab:

- **HTTP / HTTPS / SOCKS5**: Proxy host, port, and optional credentials (saved to Keychain)
- **SSH Jump Host**: Select any saved asset as a bastion; optional separate bastion key & passphrase

Timeout defaults to 12 seconds when set to `0`.

### Application Settings

Open via the top-right gear button or `⌘,`:

| Tab | Options | Defaults |
| --- | --- | --- |
| Appearance | Theme mode, UI font, animations, remote telemetry rail | Follow system; animations & telemetry on |
| Terminal | Font family, font size, line height, scrollback, cursor style & blink | Menlo 13, 1.25 line height, 10,000 lines, blinking block |
| Interaction | Copy on select, confirm multi-line paste, confirm closing active tab | Copy on select off; both confirmations on |
| Transfer & Logs | Log directory, local SFTP directory, heartbeat, timeout, terminal type, charset | `~/Documents/hexshell-logs`, `~/Downloads`, 30s heartbeat, 12s timeout, `xterm-256color`, Auto |
| Highlight Rules | Keyword/regex, color, enabled toggle | Empty (built-in rules active) |

Supported charsets: Auto, UTF-8, GB18030, GBK, BIG5, ISO-8859-1 (overridable per connection). Saving custom highlight rules replaces the built-in set; removing all custom rules restores built-in highlighting.

### Import, Export & Batch Operations

Sidebar action bar:

- **Import**: Supports HexShell JSON, CSV, and OpenSSH `config` with automatic format detection
- **Export**: Exports connection metadata to JSON (excludes Keychain secrets)
- **Batch Manage**: Multi-select assets to bulk-edit shared fields or bulk-delete

Hovering an asset row exposes quick actions to edit, duplicate, or delete.

### Launching from Mingyu

Mingyu (DAS-Security bastion) uses a fixed client list. You can reuse its **ZOC** parameter template and point the executable path directly to HexShell (official ZOC does not need to be installed).

In Mingyu **Ops Config → SSH / TELNET / Rlogin**:

| Field | Recommended Value | Notes |
| --- | --- | --- |
| Local Client | `ZOC` | Used to generate launch arguments |
| Launch Path | `/Applications/hexshell.app/Contents/MacOS/hexshell` | Must point to the inner binary |
| Terminal Type | `xterm-256color` | Fallback to `VT100` if unavailable |
| Encoding | `UTF-8 (Default)` | Adjust if the target host uses another charset |
| Session Title | `Asset IP` | Any Mingyu title variable is supported |

When launched from Mingyu, HexShell presents a **Bastion Connection Request** confirmation dialog:

1. Review source, target host, port, and username.
2. Click **Confirm & Connect** to open an ephemeral session.
3. Ephemeral sessions are never added to the sidebar or Keychain; reconnect by re-launching from Mingyu.
4. If HexShell is already running, the single-instance lock brings the existing window to the foreground instead of spawning a duplicate window.

If target parameters cannot be recognized, inspect the sanitized diagnostic log:

```text
~/Library/Application Support/hexshell/integration/last-external-launch.json
```

Only argument counts, flag names, and URL field names are recorded — never hosts, usernames, or passwords.

If your portal only launches by application name without a custom executable path field, build the `ZOC.app` shim via `scripts/build-zoc-adapter.sh` (or `./build.sh adapter`).

### Data Locations

| Data | Path |
| --- | --- |
| Connections & tunnels | `~/Library/Application Support/hexshell/assets.json` (`0600`) |
| Quick commands | `~/Library/Application Support/hexshell/quickcmds.json` |
| Command history | `~/Library/Application Support/hexshell/history.json` |
| File sync history | `~/Library/Application Support/hexshell/synchistory.json` |
| App settings & highlight rules | `~/Library/Application Support/hexshell/settings.json` |
| Host fingerprints | `~/Library/Application Support/hexshell/known_hosts` |
| Session recordings | Configured log directory (default `~/Documents/hexshell-logs`) |
| Passwords & passphrases | macOS Keychain, service `hexshell` |

All configuration lives locally. Back up the JSON files above to preserve settings; passwords must be re-entered on a new machine because Keychain items are not exported with JSON.

### Keyboard Shortcuts

Native menu shortcuts under **Tabs / Terminal / View**:

| Shortcut | Action |
| --- | --- |
| `⌘T` | New tab |
| `⌘K` | Focus connection search (auto-expands sidebar if collapsed) |
| `⌘W` | Close current tab or split pane |
| `⌘⇧[` / `⌘⇧]` | Previous / next tab |
| `⌘1`–`⌘9` | Jump to tab 1–9 |
| `⌘,` | Open application settings |
| `⌘F` | Search terminal scrollback (switches to in-file search when the SFTP editor is open) |
| `⌘⇧K` | Clear local terminal scrollback |
| `⌘D` | Split vertically |
| `⌘⇧D` | Split horizontally |
| `⌘+` / `⌘-` / `⌘0` | Increase, decrease, or reset terminal font size |

In **Pure Terminal** mode, all native menu shortcuts above are suspended so keystrokes pass directly to the remote host.

---

## Development, Testing & Build

### Prerequisites

- macOS 13+ (Go runtime links against macOS 13.0)
- Go 1.26+ (Wails v2.16 requires Go 1.25+)
- Node.js 20+ (for Vue 3 + TypeScript + Vite builds and frontend tests)
- `wails` CLI: `go install github.com/wailsapp/wails/v2/cmd/wails@v2.16.0`

`build.sh` automatically detects the newest local toolchain and defaults to `goproxy.cn` / `npmmirror` mirrors (override `GOPROXY`, `GOSUMDB`, or `npm_config_registry` as needed).

```bash
./build.sh test     # Run Go race-detector tests (including in-process SSH e2e tests)
./build.sh build    # Build frontend & package build/bin/hexshell.app
./build.sh app      # Package and launch the macOS app
./build.sh dev      # Start Wails hot-reload development mode
```

Frontend typecheck, build, and unit tests:

```bash
cd frontend
npm run build                  # vue-tsc typecheck + Vite production build
node --test tests/*.test.mjs   # Run 35 frontend logic & regression unit tests
```

To skip interactive macOS Keychain tests in headless/CI environments:

```bash
HEXSHELL_SKIP_KEYCHAIN_TEST=1 ./build.sh test
```

End-to-end headless self-test (spawns a temporary in-process SSH/SFTP server to verify terminal geometry, echo round-trip, auto-open SFTP, upload, drag-drop routing, paste upload, SFTP-SUDO, and panel width persistence, then restores prior state):

```bash
./scripts/selftest.sh
```

### GitHub Actions CI & Release Packaging

Two GitHub Actions workflows are included out of the box (running on `macos-15`, zero secrets required):

- **[CI](.github/workflows/ci.yml)**: Runs on pushes to `main`/`master` and every pull request — executes frontend typecheck/build, 35 frontend unit tests, Go race tests, and a macOS `.app` bundle build check.
- **[Release macOS](.github/workflows/release.yml)**: Triggered on `v*` tag pushes (or manually via **Run workflow**). Verifies tests, then builds and packages all three macOS targets in parallel:
  - `HexShell-<version>-macos-arm64.{dmg,zip}` (Apple Silicon)
  - `HexShell-<version>-macos-amd64.{dmg,zip}` (Intel x86_64)
  - `HexShell-<version>-macos-universal.{dmg,zip}` (Universal binary)
  - On tag pushes, generates `SHA256SUMS.txt` and publishes a GitHub Release automatically (tags containing `-`, such as `v0.3.0-beta.1`, are marked as pre-releases).

To cut a release:

```bash
git tag v0.2.0
git push origin v0.2.0
```

Builds default to ad-hoc signing with no secrets required. To enable Apple Developer ID signing and notarization later, configure these optional repository secrets under **Settings → Secrets and variables → Actions**:

| Secret | Description |
| --- | --- |
| `APPLE_CERTIFICATE_P12` | Base64-encoded Developer ID Application `.p12` certificate |
| `APPLE_CERTIFICATE_PASSWORD` | Password for the `.p12` certificate |
| `APPLE_SIGNING_IDENTITY` | Signing identity (e.g. `Developer ID Application: Name (TEAMID)`) |
| `APPLE_ID` / `APPLE_TEAM_ID` / `APPLE_APP_SPECIFIC_PASSWORD` | Optional; enables `notarytool` notarization and DMG stapling |

### Feature Parity vs. HexHub Shell

| HexHub Shell Capability | HexShell | Notes |
| --- | --- | --- |
| SSH profiles (General / Tunnels / Proxy / Env / Advanced) | Supported | Full field coverage |
| Auth: Password / Key / Passphrase / `ssh-agent` / None / Keyboard-Interactive | Supported | Separate bastion key/passphrase; OTP prompts |
| Proxy: HTTP / HTTPS / SOCKS5 / SSH Jump Host | Supported | Includes proxy auth & dedicated timeout |
| Tunnels: Local / Remote / Local SOCKS5 / Remote SOCKS5 | Supported | Auto-start, disable, and auto-recovery on reconnect |
| Interactive terminal | Supported | xterm.js 6, defaults to `xterm-256color` |
| Multi-tab + horizontal/vertical split panes | Supported | Independent SSH sessions per split |
| SFTP browse, filter, sort, upload, download, chmod, inline edit, image preview | Supported | Recursive transfers, conflict resolution, remote extract |
| Live remote log tail | Supported | Incremental polling, keyword filter, highlight, auto-scroll |
| Auto-open SFTP, drag-drop upload, paste upload | Supported | Paste upload reads macOS `NSPasteboard` in Go |
| Transfer Center & sync history | Supported | Chunked parallel transfers, cancel, direction filter |
| Command history, quick commands, input broadcast, batch run | Supported | Sensitive history filtering; PROD/broadcast danger guard |
| Output highlighting, session recording, OSC 7 cwd sync | Supported | Custom highlight rules replace built-ins |
| Import / export, batch edit, host-key verification | Supported | Rejects changed fingerprints by default; backend also exposes `CopyID` |
| SFTP-SUDO & draggable panel width | Supported | Verified by live directory listing; width persisted |
| Cross-server file copy | Supported | Relayed locally via **Copy to Server** |
| JAR quick deploy | Supported | Probes running Java process & launch args |
| X11 forwarding / lrzsz / trzsz | Not implemented | Disabled toggles in UI |
| `hex-rz` / `hex-sz` / `hex-edit` / `hex-open` | Not implemented | Proprietary commands not replicated |
| Database client / SQL editor | Out of scope | Explicitly excluded |

### Project Structure

```text
.github/workflows/                     GitHub Actions CI & macOS multi-arch release workflows
main.go                                Window config, native menu shortcuts, single-instance lock
app.go                                 Wails-bound backend API
external_launch.go                     External bastion (e.g. Mingyu) launch parser
internal/model/                        Shared Go/TS models (secret-free)
internal/store/                        JSON persistence (assets, settings, quick cmds, history)
internal/secret/                       macOS Keychain integration
internal/sshx/                         SSH dialing, sessions, SFTP, chunked transfer, log tail, extract, tunnels, proxies, JAR deploy
frontend/vite.config.ts                Vite build & vendor chunk splitting (vue / icons / xterm)
frontend/src/App.vue                   Workbench shell, tabs, splits, sidebar, async modal orchestration
frontend/src/components/               Terminal, SFTP, AssetEditor, Settings, telemetry, quick-cmd & context menus
frontend/src/components/sftp/          Lazy-loaded SFTP modals (editor, log tail, preview, chmod, remote copy, transfer center)
frontend/src/lib/                      Pure logic helpers (command guard, SFTP filter/sort, history filter, presets, selftest)
frontend/tests/                        node:test unit & regression suites + UI smoke tests
```

Four implementation notes:

- **Chunked Parallel Transfers**: Files ≥ 2 MiB are split into 1 MiB chunks across 4 concurrent workers; any chunk failure discards partial data and falls back to single-stream transfer.
- **Zero-Loss Login Banner**: Remote servers may emit login banners before the frontend mounts xterm. The backend buffers up to 512 KB and replays it once `ReadySession` is called.
- **ANSI-Safe Highlighting**: Highlighting operates strictly on printable segments while passing CSI/OSC escape sequences untouched; invalid regexes are skipped safely.
- **Lazy Loading & Slim First Paint**: All non-initial modals, the SFTP panel, and xterm terminal panes are loaded on demand via `defineAsyncComponent`. Initial JS payload is ~216 kB (~76 kB gzip), deferring xterm (~496 kB) until the first terminal session opens.

### Known Limitations

- Local packages use ad-hoc code signing; public distribution requires Apple Developer ID signing and notarization
- X11 forwarding, lrzsz / trzsz, and `hex-*` commands are not implemented
- Split panes open independent SSH sessions to the same asset rather than remote terminal multiplexing (such as `tmux`)
- Single-instance lock (`com.hexshell.desktop`) keeps one main window active at a time

### Contributing & License

Issues and Pull Requests are welcome — please see [CONTRIBUTING.md](CONTRIBUTING.md) for local setup and verification steps.

Licensed under the [Apache License 2.0](LICENSE).
