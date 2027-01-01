<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo-dark.svg">
    <img src="docs/assets/logo-light.svg" alt="sandwarden logo" width="128" height="128">
  </picture>
</p>

<h1 align="center">sandwarden</h1>

A desktop control panel for **Docker Sandboxes** — isolated environments where coding agents and their
tools can work on your projects safely.

sandwarden brings a fleet of sandboxes into one place instead of spreading it across CLI flags,
terminal windows and project directories. Create a sandbox with the workspaces, tools, mounts and
network access it needs; reuse profiles and shared caches so every new environment starts ready to
work; and manage secrets without writing their values into configuration files. From the same
window you can start, stop and inspect sandboxes, open an interactive terminal, and follow the live
egress log to see which hosts the proxy allows or blocks, with desktop notifications when something
new is denied.

Everything is stored as plain files on disk, so sandbox definitions can be reviewed, versioned,
shared and recreated identically. The same files drive both the desktop app and the `sandwarden`
CLI, keeping interactive work and automation in sync.

## Creating a sandbox

![Creating a sandbox from the form editor](docs/assets/create-sandbox.gif)

Fill in the form editor, choose the agent, workspace and resources it needs, then create the
sandbox. Every setting is written to a portable `sbxenv.yaml` that can be committed, shared or
reused from the CLI.

## Features

- **Sandboxes** — create (agent, workspaces with optional in-container targets, CPUs/memory, published
  ports, environment and env files, kit arguments, skills mode, static MCP set, `--deny-network`,
  a per-sandbox `--network-policy open|balanced|closed`, clone), list, inspect, start/stop, delete,
  run an interactive terminal, and manage bind mounts.
- **Profiles** — named allow/deny bundles compiled into sandbox-scoped `sandboxd` policy rules. A profile
  can be the *default* for new sandboxes and *global* to every sandbox. A profile is a whitelist **plus**
  shared caches and mounts.
- **Skills** — wraps the global native `sbx skills` store (no separate skill git stores or per-profile
  skills/commands).
- **Shared caches** — bind-mount host directories (Go module and build caches, npm, pnpm, yarn presets)
  into sandboxes, shareable across them and auto-attached on creation. Since `sbx v0.54+`, mounts
  persist across stop/start.
- **Secrets** — manage service, registry and custom secrets through the `sbx` CLI, including
  import. sandwarden never writes secret values into a spec: the create form,
  `sandwarden create --env` and `--kit-arg` reject values that look like credentials (known prefixes
  such as `sk-`, `ghp_`, `xoxb-`, AWS keys, PEM blocks, long high-entropy tokens); a bare `KEY` reads
  the value from the host environment, and `sandwarden doctor` scans existing specs.
- **Traffic** — live egress proxy allow/deny log per sandbox, native desktop notifications for newly
  blocked hosts, and ad-hoc policy actions.
- **Search** — Ctrl/Cmd+K opens a BM25 search over fleet configuration and catalogs: sandboxes
  (including stopped ones), profiles, shared caches, and kit items, with deep links that open or
  highlight the hit.
- **Raw config viewer** — inspect a sandbox or profile's `sbxenv.yaml` (or legacy `spec.yaml`) and
  `sandwarden.yaml` read-only (syntax coloring, line numbers, copy), with per-file parse errors shown.
- **Settings** — connection health, shared caches and notification preferences.

## Architecture

```
main.go              Wails bootstrap: window, services, embedded assets
internal/app         domain services and background event/traffic/stats loops
internal/cli         headless sandwarden commands (cobra) wrapping sbx
internal/desktop     Wails binding surface (each exported method becomes a typed TS binding)
internal/fleet       filesystem-backed configuration (the source of truth)
internal/sbx         sandboxd client (unix-socket JSON API + sbx CLI)
internal/store       SQLite index: discovered kit catalogs and the applied-rules ledger
web/                 React 19 + Vite + TanStack Query UI (web/src/bindings is generated)
```

- The UI and backend are a single desktop app: the React frontend runs inside the Wails webview and
  talks to the Go backend over in-process bindings and events, with no HTTP or websocket server.
- Realtime updates flow through one Wails event channel (`hub:event`).
- Every sandbox is a **directory**: an `sbxenv.yaml` primary config plus a slim `sandwarden.yaml`
  delta (legacy `spec.yaml` sandboxes are still loaded and can be converted with
  `sandwarden migrate`). Profiles and caches are files too. Files are the source of truth; SQLite
  only caches discovered kit catalogs and tracks the policy rules sandwarden applied. Kit store
  checkouts live in a per-user data directory (see [Configuration](#configuration)).
- The same binary is a CLI: `sandwarden run`, `start`, `stop`, `restart`, `rm`, `apply`,
  `create`, `recreate`, `status`, `validate`, `import`, `export`, `migrate`, `kit add`, `doctor`,
  and a raw `sandwarden sbx …` passthrough. Every mutating command applies the files, and since
  `sbx v0.54+` bind mounts persist across stop/start.

## Requirements

**Runtime**

- A Linux desktop, either with the AppImage (bundles GTK3/WebKitGTK) or with GTK3 / WebKitGTK
  installed for the plain binary (Debian/Ubuntu: `libgtk-3-0 libwebkit2gtk-4.1-0`), or macOS.
  Native notifications need an `.app` bundle, so the standalone macOS binary logs that they are
  disabled and runs without them.
- Docker Sandboxes **v0.54.0 or newer** installed on the host: the `sandboxd` daemon (unix socket)
  and the `sbx` CLI on `PATH` (or `SBX_BINARY` pointing at it). `sbx v0.54+` adds persistent bind
  mounts across stop/start and `sbx port`.

**Build**

- Go 1.26+
- Node.js 24+ and npm
- On Linux, GTK3 / WebKitGTK development headers, `pkg-config` and a C toolchain:

  ```sh
  sudo apt install build-essential pkg-config libgtk-3-dev libwebkit2gtk-4.1-dev libx11-dev
  ```

- On macOS, the Xcode command line tools (`xcode-select --install`).
- Optional: the Wails v3 CLI, needed to regenerate the committed TypeScript bindings and to build
  the AppImage:

  ```sh
  go install github.com/wailsapp/wails/v3/cmd/wails3@latest
  # on a GTK3-only distribution (Ubuntu 22.04, Debian 12), install it with the
  # same build tag the app uses so it links against WebKit2GTK 4.1:
  go install -tags gtk3 github.com/wailsapp/wails/v3/cmd/wails3@latest
  ```

- Optional: Docker with buildx for the container builds.

## Install

Prebuilt binaries are published for Linux (amd64) and macOS (Apple silicon). Two one-liners:

```sh
# latest stable release
curl -fsSL https://raw.githubusercontent.com/JLugagne/sandwarden/main/install.sh | bash

# rolling unstable pre-release (main branch)
curl -fsSL https://raw.githubusercontent.com/JLugagne/sandwarden/main/install-unstable.sh | bash
```

The scripts verify the release checksum and install to `~/.local/bin/sandwarden`
(`SANDWARDEN_INSTALL_DIR` overrides the location). Pin a version with `SANDWARDEN_VERSION=v0.6.0`,
or pass a channel directly: `... | bash -s unstable`.

Once installed, `sandwarden upgrade` replaces the binary in place with the newest stable release
(`sandwarden upgrade unstable` follows the rolling pre-release, and `sandwarden upgrade v0.6.0`
pins a tag). The download is verified against the release `checksums.txt` before anything is
replaced. `sandwarden upgrade --check` reports the target version without downloading, and
`--force` reinstalls the current version. On macOS the whole `sandwarden.app` bundle is replaced and
on Linux the running AppImage file is replaced, so restart the desktop app afterwards.

Stable releases are cut from `v*` tags. The Settings page checks the latest stable release and reports
when an update is available, with the install command to run.

### Portable AppImage (Linux)

Each release also publishes `sandwarden_linux_amd64.AppImage`: a single file that bundles GTK3,
WebKitGTK and WebKit's helper processes, so nothing has to be installed to get a window — no
`libgtk-3-0`, no `libwebkit2gtk-4.1-0`.

```sh
curl -fLO https://github.com/JLugagne/sandwarden/releases/latest/download/sandwarden_linux_amd64.AppImage
chmod +x sandwarden_linux_amd64.AppImage
./sandwarden_linux_amd64.AppImage
```

The one-line installer supports it as well; it installs the image as `~/.local/bin/sandwarden`, so
the command name and the CLI subcommands stay the same:

```sh
# latest stable release
curl -fsSL https://raw.githubusercontent.com/JLugagne/sandwarden/main/install.sh | SANDWARDEN_PACKAGE=appimage bash

# rolling pre-release from main
curl -fsSL https://raw.githubusercontent.com/JLugagne/sandwarden/main/install.sh | SANDWARDEN_PACKAGE=appimage bash -s unstable
```

Things to know:

- **FUSE**: a type-2 AppImage mounts itself with FUSE 2. Ubuntu 22.04+ does not ship `libfuse.so.2`
  by default; install `libfuse2`, or run it with
  `APPIMAGE_EXTRACT_AND_RUN=1 ./sandwarden_linux_amd64.AppImage`.
- **glibc is not bundled**: release images are built on Ubuntu 22.04 (glibc 2.35), so they start on
  Ubuntu 22.04, Debian 12 and newer. Older distributions need a local build on that distribution.
- **Still needed on the host**: the Docker Sandboxes `sandboxd` daemon/socket, the `sbx` CLI, and a
  working X11/Wayland session with GPU drivers. The AppImage only removes the GTK/WebKit install.
- **Upgrades**: `sandwarden upgrade` rewrites the running AppImage file (`$APPIMAGE`) in place, so the
  path and command name never change. Restart the app afterwards.
- **Blank window on Wayland/NVIDIA**: try
  `WEBKIT_DISABLE_DMABUF_RENDERER=1 ./sandwarden_linux_amd64.AppImage`.

## Build and run with make

```sh
git clone https://github.com/JLugagne/sandwarden.git
cd sandwarden
make build     # builds the frontend, then the Go binary into bin/sandwarden
make run       # builds and launches the app
```

`make build` regenerates the Wails bindings, installs the frontend dependencies, builds the frontend
into `web/dist` and embeds it into the binary.

For development with Vite HMR inside the webview and Go hot-restart:

```sh
make dev       # wails3 dev
```

Other targets:

| Target | Purpose |
| --- | --- |
| `make check` | `fmt` + `vet` + Go tests + frontend tests |
| `make test` | Go and frontend tests |
| `make test-go` | Go tests only (no frontend build needed) |
| `make test-race` | Go tests with the race detector |
| `make typecheck` | TypeScript typecheck |
| `make bindings` | Regenerate `web/src/bindings` from the Go services |
| `make vet` / `make fmt` / `make tidy` | Go vet / formatting / `go mod tidy` |
| `make web` / `make web-test` | Build the frontend / run its unit tests |
| `make dev-web` | Vite dev server only (frontend-only; Wails bindings are unavailable in a browser) |
| `make install` | `go install` with the `gtk3,production` tags (run `make web` first so the real frontend is embedded) |
| `make appimage` | Package the built binary into `bin/sandwarden_linux_<arch>.AppImage` (needs the Wails CLI) |
| `make clean` | Remove `bin/` and `web/dist` |

`make appimage` runs `build/linux/appimage.sh`, which stages the icon and `.desktop` entry and calls
`wails3 generate appimage` (`linuxdeploy` + the GTK plugin fetch and bundle the GTK/WebKit stack).
glibc is never bundled, so build on the oldest distribution you want to support — the release
workflow builds it inside an Ubuntu 22.04 container for exactly that reason.

The Go suite needs no daemon and no network: the `internal/app` and `internal/cli` tests run
against a fake sandboxd unix socket and fake `sbx` binaries.

## Docker

Build the runtime image:

```sh
make image                  # docker build -t sandwarden:local .
```

sandwarden is a GUI: the container needs your display, the `sandboxd` socket and the `sbx` binary.
The following mounts the sandboxd socket, persists the app state and data, and reuses the host `sbx`:

```sh
docker run --rm \
  -e DISPLAY \
  -v /tmp/.X11-unix:/tmp/.X11-unix \
  -e DOCKER_SANDBOXES_API=/run/sandboxd.sock \
  -v "$HOME/.local/state/sandboxes/sandboxes/sandboxd/sandboxd.sock:/run/sandboxd.sock" \
  -e XDG_STATE_HOME=/state -e XDG_DATA_HOME=/data -e XDG_CONFIG_HOME=/config \
  -v "$HOME/.local/state/sandwarden:/state/sandwarden" \
  -v "$HOME/.local/share/sandwarden:/data/sandwarden" \
  -v "$HOME/.config/sandwarden:/config/sandwarden" \
  -v "$(command -v sbx):/usr/local/bin/sbx:ro" \
  sandwarden:local
```

If the window fails to open, share your X authority as well
(`-e XAUTHORITY=/root/.Xauthority -v "$XAUTHORITY:/root/.Xauthority:ro"`) or allow local clients with
`xhost +local:`.

To extract only the binary instead of running the container:

```sh
make image-binary           # docker buildx build --target binary --output type=local,dest=bin .
```

The Docker build does not need the Wails CLI: the TypeScript bindings are committed and only
regenerated with `make bindings`.

## Configuration

| Flag | Environment variable | Default |
| --- | --- | --- |
| `-socket` | `DOCKER_SANDBOXES_API` | Linux: `~/.local/state/sandboxes/sandboxes/sandboxd/sandboxd.sock`<br>macOS: `~/Library/Application Support/com.docker.sandboxes/sandboxes/sandboxd/sandboxd.sock` |
| `-config` | `SANDWARDEN_CONFIG_DIR` | `~/.config/sandwarden` (or `$XDG_CONFIG_HOME/sandwarden`) |
| `-db` | `XDG_STATE_HOME` | `~/.local/state/sandwarden/sandwarden.db` |
| | `SBX_BINARY` | `sbx` found on `PATH` |
| | `XDG_DATA_HOME` | kit store checkouts under `~/.local/share/sandwarden/kit-stores/<slug>/` |

## Declarative files

The configuration directory is the source of truth. Sandboxes use `sbxenv.yaml` as their primary
configuration plus a slim `sandwarden.yaml` delta for fields `sbxenv.yaml` cannot express (legacy
`spec.yaml` sandboxes are still loaded as a fallback and can be converted with
`sandwarden migrate`). Profiles use a kit-format `spec.yaml` plus a `sandwarden.yaml` sidecar:

```
config.yaml                        # global preferences (terminal launcher, notifications)
sandboxes/<slug>/sbxenv.yaml       # primary sandbox config (agent, kits, workspace, env, ports)
sandboxes/<slug>/sandwarden.yaml   # slim delta: profiles, caches, mounts, run args, create extras
profiles/<slug>/spec.yaml          # permissions.network allow/deny = the profile rules
profiles/<slug>/sandwarden.yaml    # default/global flags, mounts, caches
caches/<slug>/sandwarden.yaml      # host path, target, read-only, auto-attach, enabled
stores/kits/<slug>.yaml            # git kit store registrations (url, ref, auth)
```

The complete field-by-field reference for the configuration schema, slugs and canonical names,
cache references, opt-outs, `create:` parameters and the `incomplete` marker is in
[docs/configuration.md](docs/configuration.md).

Starting a sandbox — from the GUI or with `sandwarden start` — applies its profile rules, profile
and direct mounts, and caches. Since `sbx v0.54+`, `sbx mount`/`sbx umount` persist across
stop/start, so no background watcher or autostart service is needed. `sandwarden run <sandbox>`
goes further: it creates the sandbox from its files if it no longer exists, starts it, applies
everything and attaches.

Deleting a sandbox keeps its config directory by default (`sandwarden rm` or the GUI
offer a purge option), so `sandwarden run` can recreate it identically. Recreating a
sandbox needs the create parameters recorded in the sidecar; sandboxes imported from the
daemon are marked `incomplete: true` when some of them are not recoverable.

`sandwarden import [SANDBOX...]` (or **Import existing** on the Sandboxes page) adopts
daemon sandboxes that have no config directory and reports which adoptions are incomplete.
Incomplete configs are badged in the GUI and shown as `config=incomplete` by
`sandwarden status`; a `recreate` warns first, because CPU, memory and environment were not
recoverable. The sandbox page's **Complete this config** action records those values and
clears the marker.

`sandwarden kit add SANDBOX REF` (GUI: **Attach kit**) adds a mixin to an existing sandbox
without deleting it: sbx swaps the container for one created with the kit appended, so
kit-owned volumes (agent session state) and a `--clone` sandbox's working tree are
preserved. The reference is recorded in `create.kits` and survives a later recreate. Pass
`--kit-arg name=value` (or `kit.name=value`) to supply arguments the kit declares; they are recorded
in `create.kitArgs` too.

Creating a sandbox in the GUI is a two-step flow: **New sandbox** opens the
`sbxenv.yaml` editor (or **Open sbxenv.yaml** loads an existing file directly),
where the full sbxenv schema — agent, kits and args, workspaces, mounts, env,
sandbox options, secrets, bindings, registries, MCP servers, ports and host
lifecycle commands — can be edited and saved. **Create sandbox** then runs
`sbx env create` against that file, so every sbxenv feature applies, and records
the resulting config directory.

Files are also the interface for other tools. `sandwarden export --sbxenv SANDBOX` renders a
sandbox as an `sbxenv.yaml` for sbx's experimental `sbx env` command, reporting every field
sbxenv cannot express on stderr ([docs/sbxenv.md](docs/sbxenv.md)). `sandwarden ls`, `status`,
`apply`, `start` and `import` accept `--json` with a stable schema
([docs/cli.md](docs/cli.md)).

Newer `sbx` releases add create options over time. sandwarden reads the installed version and
refuses a create, recreate or `kit add` that needs a newer `sbx` before invoking it, and reports
affected configs in the sandbox page, `validate`, `doctor` and `status --json`. The feature table
and minimum versions are in [docs/compatibility.md](docs/compatibility.md).

sandwarden does not watch the configuration directory — reloading stays an explicit action,
so the app never races your editor or the CLI. It fingerprints every file it loads and stats
them on window focus and every few seconds: a file changed on disk gets a "changed on disk"
badge and a one-click **Reload from disk** that only re-reads the fleet, never mutates the
daemon.

## Data

- SQLite is an index: discovered kit catalogs, per-store sync state, and the
  ledger of policy rules sandwarden installed (so it only ever removes its own rules).
- On startup sandwarden checks every registered store: when its catalog is empty or its
  checkout directory is missing it re-clones and re-discovers it automatically (a few at a
  time). A failing remote is reported on the store's sync state and never blocks startup;
  a manual Refresh stays available per store.
- Git stores are cloned into deterministic directories derived from their slug.
- Deleting the index only forces a re-discovery; nothing else on the host is modified.

## License

No license has been chosen yet.
