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

- **Sandboxes** — create, start, stop, inspect and delete sandboxes with agents, workspaces,
  CPUs/memory, ports, env and env files, kits, mounts and network policy; open an interactive
  terminal, clone, or configure every option from the form editor.
- **Profiles** — reusable allow/deny network policies, assignable per sandbox or globally, bundling
  shared caches and mounts with them.
- **Skills** — manage the global native `sbx skills` store.
- **Shared caches** — bind-mount host directories (Go, npm, pnpm, yarn presets) into sandboxes and
  reuse them across environments.
- **Secrets** — manage service, registry and custom secrets through `sbx`, including import, without
  writing secret values into config files. Values that look like credentials are rejected, and
  `sandwarden doctor` scans existing specs.
- **Traffic** — live egress proxy allow/deny log per sandbox, native desktop notifications for newly
  blocked hosts, and ad-hoc policy actions.
- **Search** — Ctrl/Cmd+K searches sandboxes, profiles, shared caches and kit items, with deep links
  that open or highlight the result.
- **Raw config viewer** — inspect a sandbox or profile's `sbxenv.yaml` and `sandwarden.yaml`
  read-only, with syntax coloring, line numbers and copy.
- **Settings** — connection health, shared caches and notification preferences.

## Requirements

- A Linux desktop — either the portable AppImage (bundles GTK3/WebKitGTK) or the plain binary with
  `libgtk-3-0 libwebkit2gtk-4.1-0` installed — or macOS. Native notifications on macOS require the
  `.app` bundle.
- Docker Sandboxes **v0.54.0 or newer** installed on the host: the `sandboxd` daemon and the `sbx`
  CLI on `PATH` (or `SBX_BINARY` pointing at it).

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
  Ubuntu 22.04, Debian 12 and newer.
- **Still needed on the host**: the Docker Sandboxes `sandboxd` daemon/socket, the `sbx` CLI, and a
  working X11/Wayland session with GPU drivers. The AppImage only removes the GTK/WebKit install.
- **Upgrades**: `sandwarden upgrade` rewrites the running AppImage file (`$APPIMAGE`) in place, so the
  path and command name never change. Restart the app afterwards.
- **Blank window on Wayland/NVIDIA**: try
  `WEBKIT_DISABLE_DMABUF_RENDERER=1 ./sandwarden_linux_amd64.AppImage`.

## Configuration

| Flag | Environment variable | Default |
| --- | --- | --- |
| `-socket` | `DOCKER_SANDBOXES_API` | Linux: `~/.local/state/sandboxes/sandboxes/sandboxd/sandboxd.sock`<br>macOS: `~/Library/Application Support/com.docker.sandboxes/sandboxes/sandboxd/sandboxd.sock` |
| `-config` | `SANDWARDEN_CONFIG_DIR` | `~/.config/sandwarden` (or `$XDG_CONFIG_HOME/sandwarden`) |
| `-db` | `XDG_STATE_HOME` | `~/.local/state/sandwarden/sandwarden.db` |
| | `SBX_BINARY` | `sbx` found on `PATH` |
| | `XDG_DATA_HOME` | kit store checkouts under `~/.local/share/sandwarden/kit-stores/<slug>/` |

Sandboxes, profiles, caches and preferences are stored as plain YAML files, so they can be reviewed,
versioned, shared and recreated identically. See [docs/configuration.md](docs/configuration.md) for
the file layout and complete schema reference.

## Documentation

- [Configuration and file schema](docs/configuration.md)
- [CLI reference and JSON output](docs/cli.md)
- [sbxenv export and compatibility](docs/sbxenv.md)
- [Secrets handling](docs/secrets.md)
- [sbx version compatibility](docs/compatibility.md)
- [Fleet locking](docs/locking.md)

## Contributing

Development setup, architecture, build targets, Docker builds and internal details live in
[CONTRIBUTE.md](CONTRIBUTE.md).

## License

No license has been chosen yet.
