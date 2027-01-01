package update

import (
	"os"
	"path/filepath"
	"strings"
)

// appImageEnv is exported by the AppImage runtime with the path of the running
// .AppImage file. appDirEnv points to the mounted AppImage root directory.
const (
	appImageEnv = "APPIMAGE"
	appDirEnv   = "APPDIR"
)

// appImageAsset is the published AppImage for the running architecture.
func appImageAsset() string {
	return "sandwarden_linux_" + goarch + ".AppImage"
}

// runningAppImage reports the AppImage file backing the running process. The
// binary inside an AppImage is read-only, so upgrades must replace the image
// itself instead of the executable.
func runningAppImage() (string, bool) {
	if goos != "linux" {
		return "", false
	}
	path := strings.TrimSpace(os.Getenv(appImageEnv))
	if path == "" {
		return "", false
	}
	if appDir := strings.TrimSpace(os.Getenv(appDirEnv)); appDir != "" {
		resolvedDir, err := filepath.EvalSymlinks(appDir)
		if err != nil {
			return "", false
		}
		exe, err := os.Executable()
		if err != nil {
			return "", false
		}
		resolvedExe, err := filepath.EvalSymlinks(exe)
		if err != nil {
			return "", false
		}
		rel, err := filepath.Rel(resolvedDir, resolvedExe)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", false
		}
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", false
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	return resolved, true
}

// releaseAsset names the release artifact to download for this installation.
func releaseAsset() string {
	if _, ok := runningAppImage(); ok {
		return appImageAsset()
	}
	return "sandwarden_" + goos + "_" + goarch + ".tar.gz"
}
