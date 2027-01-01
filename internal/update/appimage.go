package update

import (
	"os"
	"strings"
)

// appImageEnv is exported by the AppImage runtime with the path of the running
// .AppImage file.
const appImageEnv = "APPIMAGE"

// appImageAsset is the published AppImage for the running architecture.
func appImageAsset() string {
	return "sandwarden_linux_" + goarch + ".AppImage"
}

// runningAppImage reports the AppImage file backing the running process. The
// binary inside an AppImage is read-only, so upgrades must replace the image
// itself instead of the executable.
func runningAppImage() (string, bool) {
	path := strings.TrimSpace(os.Getenv(appImageEnv))
	if path == "" {
		return "", false
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	return path, true
}

// releaseAsset names the release artifact to download for this installation.
func releaseAsset() string {
	if _, ok := runningAppImage(); ok {
		return appImageAsset()
	}
	return "sandwarden_" + goos + "_" + goarch + ".tar.gz"
}
