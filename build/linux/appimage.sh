#!/bin/sh
# Package a built sandwarden binary as a portable Linux AppImage.
#
# The AppImage bundles GTK3, WebKitGTK and WebKit's helper processes, so the
# user does not have to install them. glibc is never bundled: build on the
# oldest distribution you want to support (Ubuntu 22.04 / Debian 12) or the
# AppImage will only start on machines with an equal or newer glibc.
#
# Usage: build/linux/appimage.sh [binary] [version]
set -eu

BINARY="${1:-bin/sandwarden}"
VERSION="${2:-dev}"
ROOT="$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)"
WORK_DIR="$ROOT/bin/.appimage"
ICON_SRC="$ROOT/build/appicon.png"
DESKTOP_FILE="$ROOT/build/linux/com.jlugagne.sandwarden.desktop"

if ! command -v wails3 >/dev/null 2>&1; then
  echo "wails3 is required to build the AppImage:" >&2
  echo "  go install -tags gtk3 github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0" >&2
  echo "  (drop -tags gtk3 on a GTK4-only host)" >&2
  exit 1
fi
if [ ! -x "$BINARY" ]; then
  echo "missing binary '$BINARY': run 'make build' first" >&2
  exit 1
fi
if [ ! -f "$ICON_SRC" ]; then
  echo "missing icon '$ICON_SRC'" >&2
  exit 1
fi
if [ ! -f "$DESKTOP_FILE" ]; then
  echo "missing desktop entry '$DESKTOP_FILE'" >&2
  exit 1
fi

case "$(uname -m)" in
  x86_64 | amd64) ARCH="amd64" ;;
  aarch64 | arm64) ARCH="arm64" ;;
  *)
    echo "unsupported architecture: $(uname -m)" >&2
    exit 1
    ;;
esac

rm -rf "$WORK_DIR"
mkdir -p "$WORK_DIR"
# linuxdeploy names the in-bundle icon after the file, and the desktop entry
# points at sandwarden.png, so stage a copy with the matching name.
cp "$ICON_SRC" "$WORK_DIR/sandwarden.png"

wails3 generate appimage \
  -binary "$BINARY" \
  -icon "$WORK_DIR/sandwarden.png" \
  -desktopfile "$DESKTOP_FILE" \
  -outputdir "$ROOT/bin" \
  -builddir "$WORK_DIR/build"

# Rename to the release asset name so local builds match what `sandwarden
# upgrade` downloads from a release.
BUILT="$ROOT/bin/sandwarden-x86_64.AppImage"
if [ "$ARCH" = "arm64" ]; then
  BUILT="$ROOT/bin/sandwarden-aarch64.AppImage"
fi
FINAL="$ROOT/bin/sandwarden_linux_${ARCH}.AppImage"
mv "$BUILT" "$FINAL"
chmod 0755 "$FINAL"

# The staged AppDir is only needed while packing.
rm -rf "$WORK_DIR"

echo "AppImage written to $FINAL (version ${VERSION})"
