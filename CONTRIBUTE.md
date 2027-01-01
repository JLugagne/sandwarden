# Contributing to sandwarden

Development setup, architecture, build targets, Docker builds and internal details for people
working on sandwarden. User-facing documentation lives in [README.md](README.md).

## Build requirements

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
  checkouts live in a per-user data directory (see [Configuration in the README](README.md#configuration)).
- The same binary is a CLI: `sandwarden run`, `start`, `stop`, `restart`, `rm`, `apply`,
  `create`, `recreate`, `status`, `validate`, `import`, `export`, `migrate`, `kit add`, `doctor`,
  and a raw `sandwarden sbx …` passthrough. Every mutating command applies the files, and since
  `sbx v0.54+` bind mounts persist across stop/start.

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
