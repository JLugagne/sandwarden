package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// archiveEntry describes one member of a release tarball built by buildArchive.
type archiveEntry struct {
	name     string
	body     string
	mode     int64
	typeflag byte
	linkname string
}

// buildArchive returns a gzip-compressed tar containing the entries.
func buildArchive(t *testing.T, entries []archiveEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		typeflag := e.typeflag
		if typeflag == 0 {
			typeflag = tar.TypeReg
		}
		mode := e.mode
		if mode == 0 {
			mode = 0o644
		}
		hdr := &tar.Header{
			Name:     e.name,
			Mode:     mode,
			Typeflag: typeflag,
			Linkname: e.linkname,
		}
		if typeflag == tar.TypeReg {
			hdr.Size = int64(len(e.body))
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("write tar header %s: %v", e.name, err)
		}
		if typeflag == tar.TypeReg && e.body != "" {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatalf("write tar body %s: %v", e.name, err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("close tar: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("close gzip: %v", err)
	}
	return buf.Bytes()
}

func checksumLine(asset string, archive []byte) string {
	sum := sha256.Sum256(archive)
	return fmt.Sprintf("%x  %s\n", sum, asset)
}

// releaseFixture serves the redirect, archive and checksums endpoints.
type releaseFixture struct {
	tag        string
	asset      string
	archive    []byte
	checksums  string
	latestLoc  string // overrides the /releases/latest redirect target
	archiveHit atomic.Int32
	sumHit     atomic.Int32
}

func serveRelease(t *testing.T, f *releaseFixture) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/JLugagne/sandwarden/releases/latest":
			loc := f.latestLoc
			if loc == "" {
				loc = "/JLugagne/sandwarden/releases/tag/" + f.tag
			}
			http.Redirect(w, r, loc, http.StatusFound)
		case "/JLugagne/sandwarden/releases/download/" + f.tag + "/" + f.asset:
			f.archiveHit.Add(1)
			_, _ = w.Write(f.archive)
		case "/JLugagne/sandwarden/releases/download/" + f.tag + "/checksums.txt":
			f.sumHit.Add(1)
			_, _ = w.Write([]byte(f.checksums))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func setWebBase(t *testing.T, url string) {
	t.Helper()
	previous := webBase
	webBase = url
	t.Cleanup(func() { webBase = previous })
}

func setPlatform(t *testing.T, osName, arch string) {
	t.Helper()
	prevOS, prevArch := goos, goarch
	goos, goarch = osName, arch
	t.Cleanup(func() { goos, goarch = prevOS, prevArch })
}

func writeTarget(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir target dir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatalf("write target: %v", err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(raw)
}

func linuxArchive(t *testing.T) []byte {
	return buildArchive(t, []archiveEntry{
		{name: "sandwarden", body: "new-binary", mode: 0o755},
		{name: "README.md", body: "readme", mode: 0o644},
	})
}

func TestInstallLinuxLatest(t *testing.T) {
	setPlatform(t, "linux", "amd64")
	asset := "sandwarden_linux_amd64.tar.gz"
	archive := linuxArchive(t)
	f := &releaseFixture{tag: "v9.9.9", asset: asset, archive: archive, checksums: checksumLine(asset, archive)}
	server := serveRelease(t, f)
	setWebBase(t, server.URL)

	target := filepath.Join(t.TempDir(), "sandwarden")
	writeTarget(t, target, "old-binary")

	res, err := Install(context.Background(), InstallOptions{Current: "v1.0.0", Executable: target})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if !res.Updated || res.From != "v1.0.0" || res.To != "v9.9.9" || res.Path != target {
		t.Fatalf("unexpected result: %+v", res)
	}
	if got := readFile(t, target); got != "new-binary" {
		t.Fatalf("target content = %q, want new-binary", got)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatalf("stat target: %v", err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Fatalf("target mode = %o, want 0755", info.Mode().Perm())
	}
	if f.archiveHit.Load() != 1 {
		t.Fatalf("archive downloads = %d, want 1", f.archiveHit.Load())
	}
}

func TestInstallAlreadyUpToDate(t *testing.T) {
	setPlatform(t, "linux", "amd64")
	asset := "sandwarden_linux_amd64.tar.gz"
	archive := linuxArchive(t)
	f := &releaseFixture{tag: "v9.9.9", asset: asset, archive: archive, checksums: checksumLine(asset, archive)}
	server := serveRelease(t, f)
	setWebBase(t, server.URL)

	target := filepath.Join(t.TempDir(), "sandwarden")
	writeTarget(t, target, "old-binary")

	res, err := Install(context.Background(), InstallOptions{Current: "v9.9.9", Executable: target})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if res.Updated {
		t.Fatalf("expected no update, got %+v", res)
	}
	if res.To != "v9.9.9" {
		t.Fatalf("resolved tag = %q, want v9.9.9", res.To)
	}
	if f.archiveHit.Load() != 0 {
		t.Fatalf("archive downloads = %d, want 0", f.archiveHit.Load())
	}
	if got := readFile(t, target); got != "old-binary" {
		t.Fatalf("target content = %q, want old-binary", got)
	}
}

func TestInstallForceReinstallsSameVersion(t *testing.T) {
	setPlatform(t, "linux", "amd64")
	asset := "sandwarden_linux_amd64.tar.gz"
	archive := linuxArchive(t)
	f := &releaseFixture{tag: "v9.9.9", asset: asset, archive: archive, checksums: checksumLine(asset, archive)}
	server := serveRelease(t, f)
	setWebBase(t, server.URL)

	target := filepath.Join(t.TempDir(), "sandwarden")
	writeTarget(t, target, "old-binary")

	res, err := Install(context.Background(), InstallOptions{Current: "v9.9.9", Force: true, Executable: target})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if !res.Updated {
		t.Fatalf("expected a forced reinstall, got %+v", res)
	}
	if got := readFile(t, target); got != "new-binary" {
		t.Fatalf("target content = %q, want new-binary", got)
	}
	if f.archiveHit.Load() != 1 {
		t.Fatalf("archive downloads = %d, want 1", f.archiveHit.Load())
	}
}

func TestInstallCheckOnly(t *testing.T) {
	setPlatform(t, "linux", "amd64")
	asset := "sandwarden_linux_amd64.tar.gz"
	archive := linuxArchive(t)
	f := &releaseFixture{tag: "v9.9.9", asset: asset, archive: archive, checksums: checksumLine(asset, archive)}
	server := serveRelease(t, f)
	setWebBase(t, server.URL)

	target := filepath.Join(t.TempDir(), "sandwarden")
	writeTarget(t, target, "old-binary")

	res, err := Install(context.Background(), InstallOptions{Current: "v1.0.0", CheckOnly: true, Executable: target})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if res.Updated || res.To != "v9.9.9" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if f.archiveHit.Load() != 0 || f.sumHit.Load() != 0 {
		t.Fatalf("check-only downloaded: archive=%d checksums=%d", f.archiveHit.Load(), f.sumHit.Load())
	}
	if got := readFile(t, target); got != "old-binary" {
		t.Fatalf("target content = %q, want old-binary", got)
	}
}

func TestInstallChecksumMismatch(t *testing.T) {
	setPlatform(t, "linux", "amd64")
	asset := "sandwarden_linux_amd64.tar.gz"
	archive := linuxArchive(t)
	f := &releaseFixture{
		tag:       "v9.9.9",
		asset:     asset,
		archive:   archive,
		checksums: "deadbeef  " + asset + "\n",
	}
	server := serveRelease(t, f)
	setWebBase(t, server.URL)

	target := filepath.Join(t.TempDir(), "sandwarden")
	writeTarget(t, target, "old-binary")

	if _, err := Install(context.Background(), InstallOptions{Current: "v1.0.0", Executable: target}); err == nil {
		t.Fatal("expected a checksum mismatch error")
	}
	if got := readFile(t, target); got != "old-binary" {
		t.Fatalf("target changed after mismatch: %q", got)
	}
}

func TestInstallMissingChecksumEntry(t *testing.T) {
	setPlatform(t, "linux", "amd64")
	asset := "sandwarden_linux_amd64.tar.gz"
	archive := linuxArchive(t)
	f := &releaseFixture{
		tag:       "v9.9.9",
		asset:     asset,
		archive:   archive,
		checksums: "deadbeef  some_other.tar.gz\n",
	}
	server := serveRelease(t, f)
	setWebBase(t, server.URL)

	target := filepath.Join(t.TempDir(), "sandwarden")
	writeTarget(t, target, "old-binary")

	_, err := Install(context.Background(), InstallOptions{Current: "v1.0.0", Executable: target})
	if err == nil || !strings.Contains(err.Error(), "no entry") {
		t.Fatalf("expected a missing checksum error, got %v", err)
	}
	if got := readFile(t, target); got != "old-binary" {
		t.Fatalf("target changed after missing checksum: %q", got)
	}
}

func TestInstallRejectsUnsafeArchive(t *testing.T) {
	asset := "sandwarden_linux_amd64.tar.gz"
	cases := []struct {
		name    string
		entries []archiveEntry
	}{
		{
			name: "dotdot",
			entries: []archiveEntry{
				{name: "sandwarden", body: "new-binary", mode: 0o755},
				{name: "../evil", body: "pwned", mode: 0o644},
			},
		},
		{
			name: "symlink",
			entries: []archiveEntry{
				{name: "sandwarden", typeflag: tar.TypeSymlink, linkname: "/etc/passwd"},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setPlatform(t, "linux", "amd64")
			archive := buildArchive(t, tc.entries)
			f := &releaseFixture{tag: "v9.9.9", asset: asset, archive: archive, checksums: checksumLine(asset, archive)}
			server := serveRelease(t, f)
			setWebBase(t, server.URL)

			target := filepath.Join(t.TempDir(), "sandwarden")
			writeTarget(t, target, "old-binary")

			if _, err := Install(context.Background(), InstallOptions{Current: "v1.0.0", Executable: target}); err == nil {
				t.Fatal("expected an unsafe archive error")
			}
			if got := readFile(t, target); got != "old-binary" {
				t.Fatalf("target changed after rejected archive: %q", got)
			}
		})
	}
}

func TestInstallUnsupportedPlatform(t *testing.T) {
	setPlatform(t, "linux", "arm64")
	_, err := Install(context.Background(), InstallOptions{Current: "v1.0.0"})
	if err == nil || !strings.Contains(err.Error(), "make build") {
		t.Fatalf("expected an unsupported platform error, got %v", err)
	}
}

func TestInstallUnknownChannel(t *testing.T) {
	setPlatform(t, "linux", "amd64")
	_, err := Install(context.Background(), InstallOptions{Channel: "bogus", Current: "v1.0.0"})
	if err == nil || !strings.Contains(err.Error(), "unknown channel") {
		t.Fatalf("expected an unknown channel error, got %v", err)
	}
}

func TestInstallRejectsMalformedTag(t *testing.T) {
	setPlatform(t, "linux", "amd64")
	for _, tag := range []string{"v../../evil", "v1.0.0/x", "v1.0.0?x=1", "v"} {
		_, err := Install(context.Background(), InstallOptions{Channel: tag, Current: "v1.0.0", CheckOnly: true})
		if err == nil || !strings.Contains(err.Error(), "unknown channel") {
			t.Fatalf("tag %q: expected an unknown channel error, got %v", tag, err)
		}
	}
}

func TestInstallFallsBackToUnstable(t *testing.T) {
	setPlatform(t, "linux", "amd64")
	asset := "sandwarden_linux_amd64.tar.gz"
	archive := linuxArchive(t)
	f := &releaseFixture{
		tag:       "unstable",
		asset:     asset,
		archive:   archive,
		checksums: checksumLine(asset, archive),
		latestLoc: "/JLugagne/sandwarden/releases",
	}
	server := serveRelease(t, f)
	setWebBase(t, server.URL)

	target := filepath.Join(t.TempDir(), "sandwarden")
	writeTarget(t, target, "old-binary")

	var log bytes.Buffer
	res, err := Install(context.Background(), InstallOptions{Current: "v1.0.0", Executable: target, Log: &log})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if !res.Updated || res.To != "unstable" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if got := readFile(t, target); got != "new-binary" {
		t.Fatalf("target content = %q, want new-binary", got)
	}
	if !strings.Contains(log.String(), "unstable pre-release") {
		t.Fatalf("missing fallback log line: %q", log.String())
	}
}

func TestInstallAppImageReplacesRunningImage(t *testing.T) {
	setPlatform(t, "linux", "amd64")
	asset := "sandwarden_linux_amd64.AppImage"
	image := []byte("new-appimage")
	f := &releaseFixture{tag: "v9.9.9", asset: asset, archive: image, checksums: checksumLine(asset, image)}
	server := serveRelease(t, f)
	setWebBase(t, server.URL)

	dir := t.TempDir()
	target := filepath.Join(dir, "sandwarden.AppImage")
	writeTarget(t, target, "old-appimage")
	t.Setenv("APPIMAGE", target)

	res, err := Install(context.Background(), InstallOptions{Current: "v1.0.0"})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if !res.Updated || res.Path != target || res.To != "v9.9.9" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if got := readFile(t, target); got != "new-appimage" {
		t.Fatalf("appimage = %q, want new-appimage", got)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatalf("stat appimage: %v", err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Fatalf("appimage mode = %v, want 0755", info.Mode().Perm())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read appimage dir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "sandwarden.AppImage" {
		t.Fatalf("unexpected files left behind: %v", entries)
	}
}

// A stale APPIMAGE variable must not hijack an upgrade of a plain install.
func TestInstallIgnoresMissingAppImage(t *testing.T) {
	setPlatform(t, "linux", "amd64")
	asset := "sandwarden_linux_amd64.tar.gz"
	archive := linuxArchive(t)
	f := &releaseFixture{tag: "v9.9.9", asset: asset, archive: archive, checksums: checksumLine(asset, archive)}
	server := serveRelease(t, f)
	setWebBase(t, server.URL)

	t.Setenv("APPIMAGE", filepath.Join(t.TempDir(), "gone.AppImage"))
	exe := filepath.Join(t.TempDir(), "sandwarden")
	writeTarget(t, exe, "old-binary")

	res, err := Install(context.Background(), InstallOptions{Current: "v1.0.0", Executable: exe})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if !res.Updated || res.Path != exe {
		t.Fatalf("unexpected result: %+v", res)
	}
	if got := readFile(t, exe); got != "new-binary" {
		t.Fatalf("binary = %q, want new-binary", got)
	}
}

func TestInstallDarwinBundle(t *testing.T) {
	setPlatform(t, "darwin", "arm64")
	asset := "sandwarden_darwin_arm64.tar.gz"
	archive := buildArchive(t, []archiveEntry{
		{name: "sandwarden.app/", typeflag: tar.TypeDir, mode: 0o755},
		{name: "sandwarden.app/Contents/", typeflag: tar.TypeDir, mode: 0o755},
		{name: "sandwarden.app/Contents/MacOS/", typeflag: tar.TypeDir, mode: 0o755},
		{name: "sandwarden.app/Contents/MacOS/sandwarden", body: "new-exe", mode: 0o755},
		{name: "sandwarden.app/Contents/Info.plist", body: "new-plist", mode: 0o644},
		{name: "sandwarden.app/Contents/Resources/", typeflag: tar.TypeDir, mode: 0o755},
		{name: "sandwarden.app/Contents/Resources/marker.txt", body: "new-marker", mode: 0o644},
		{name: "README.md", body: "readme", mode: 0o644},
	})
	f := &releaseFixture{tag: "v9.9.9", asset: asset, archive: archive, checksums: checksumLine(asset, archive)}
	server := serveRelease(t, f)
	setWebBase(t, server.URL)

	apps := filepath.Join(t.TempDir(), "Applications")
	bundle := filepath.Join(apps, "sandwarden.app")
	exe := filepath.Join(bundle, "Contents", "MacOS", "sandwarden")
	writeTarget(t, exe, "old-exe")
	if err := os.WriteFile(filepath.Join(bundle, "Contents", "Info.plist"), []byte("old-plist"), 0o644); err != nil {
		t.Fatalf("write old plist: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(bundle, "Contents", "Resources"), 0o755); err != nil {
		t.Fatalf("mkdir old resources: %v", err)
	}
	if err := os.WriteFile(filepath.Join(bundle, "Contents", "Resources", "marker.txt"), []byte("old-marker"), 0o644); err != nil {
		t.Fatalf("write old marker: %v", err)
	}

	res, err := Install(context.Background(), InstallOptions{Current: "v1.0.0", Executable: exe})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if !res.Updated || res.Path != bundle || res.To != "v9.9.9" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if got := readFile(t, exe); got != "new-exe" {
		t.Fatalf("bundle exe = %q, want new-exe", got)
	}
	if got := readFile(t, filepath.Join(bundle, "Contents", "Info.plist")); got != "new-plist" {
		t.Fatalf("bundle plist = %q, want new-plist", got)
	}
	if got := readFile(t, filepath.Join(bundle, "Contents", "Resources", "marker.txt")); got != "new-marker" {
		t.Fatalf("bundle marker = %q, want new-marker", got)
	}

	entries, err := os.ReadDir(apps)
	if err != nil {
		t.Fatalf("read apps dir: %v", err)
	}
	for _, entry := range entries {
		if entry.Name() != "sandwarden.app" {
			t.Fatalf("unexpected sibling left behind: %s", entry.Name())
		}
	}
}

func TestRunningAppImagePlatformSymlinkAndAppDir(t *testing.T) {
	dir := t.TempDir()
	realImage := filepath.Join(dir, "real.AppImage")
	writeTarget(t, realImage, "img")
	linkImage := filepath.Join(dir, "link.AppImage")
	if err := os.Symlink(realImage, linkImage); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	t.Setenv("APPIMAGE", linkImage)

	// Must be skipped on non-linux platforms.
	setPlatform(t, "darwin", "arm64")
	if _, ok := runningAppImage(); ok {
		t.Fatal("runningAppImage must return false on darwin")
	}

	// On linux, symlink target must be resolved.
	setPlatform(t, "linux", "amd64")
	t.Setenv("APPDIR", "")
	got, ok := runningAppImage()
	if !ok {
		t.Fatal("expected runningAppImage true on linux without APPDIR")
	}
	wantReal, err := filepath.EvalSymlinks(realImage)
	if err != nil {
		t.Fatalf("eval symlinks: %v", err)
	}
	if got != wantReal {
		t.Fatalf("runningAppImage = %q, want resolved %q", got, wantReal)
	}

	// If APPDIR is set to a directory that does not contain os.Executable(), skip.
	t.Setenv("APPDIR", t.TempDir())
	if _, ok := runningAppImage(); ok {
		t.Fatal("runningAppImage must return false when executable is not under APPDIR")
	}
}

func TestInstallExplicitExecutableSkipsAppImage(t *testing.T) {
	setPlatform(t, "linux", "amd64")
	asset := "sandwarden_linux_amd64.tar.gz"
	archive := linuxArchive(t)
	f := &releaseFixture{tag: "v9.9.9", asset: asset, archive: archive, checksums: checksumLine(asset, archive)}
	server := serveRelease(t, f)
	setWebBase(t, server.URL)

	dir := t.TempDir()
	image := filepath.Join(dir, "sandwarden.AppImage")
	writeTarget(t, image, "old-appimage")
	t.Setenv("APPIMAGE", image)
	t.Setenv("APPDIR", "")

	exe := filepath.Join(dir, "sandwarden")
	writeTarget(t, exe, "old-binary")

	res, err := Install(context.Background(), InstallOptions{Current: "v1.0.0", Executable: exe})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if !res.Updated || res.Path != exe {
		t.Fatalf("unexpected result: %+v", res)
	}
	if got := readFile(t, image); got != "old-appimage" {
		t.Fatalf("appimage should not be modified: %q", got)
	}
	if got := readFile(t, exe); got != "new-binary" {
		t.Fatalf("exe = %q, want new-binary", got)
	}
}

func TestUniqueSiblingCreatesDirectory(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "sandwarden.app")
	p, err := uniqueSibling(base, ".new-")
	if err != nil {
		t.Fatalf("uniqueSibling: %v", err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatalf("expected staging dir to exist: %v", err)
	}
	if !info.IsDir() {
		t.Fatalf("expected staging path %q to be a directory", p)
	}
}

func TestExtractArchiveCapsTotalSize(t *testing.T) {
	setPlatform(t, "linux", "amd64")
	prev := maxExtractedSize
	maxExtractedSize = 64
	t.Cleanup(func() { maxExtractedSize = prev })

	archive := buildArchive(t, []archiveEntry{
		{name: "sandwarden", body: strings.Repeat("a", 80), mode: 0o755},
	})
	archivePath := filepath.Join(t.TempDir(), "release.tar.gz")
	if err := os.WriteFile(archivePath, archive, 0o644); err != nil {
		t.Fatalf("write archive: %v", err)
	}
	if err := extractArchive(archivePath, t.TempDir()); err == nil {
		t.Fatal("expected extracted size limit error")
	}
}

func TestFetchChecksumsRejectsOversizedFile(t *testing.T) {
	prev := maxChecksumsSize
	maxChecksumsSize = 32
	t.Cleanup(func() { maxChecksumsSize = prev })

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("a", 64)))
	}))
	defer server.Close()

	if _, err := fetchChecksums(context.Background(), server.Client(), server.URL+"/checksums.txt"); err == nil {
		t.Fatal("expected oversized checksums.txt error")
	}
}

func TestDownloadClientRejectsHTTPSDowngrade(t *testing.T) {
	client := newDownloadClient()
	httpsReq, _ := http.NewRequest(http.MethodGet, "https://github.com/a", nil)
	httpReq, _ := http.NewRequest(http.MethodGet, "http://evil.example/b", nil)
	if err := client.CheckRedirect(httpReq, []*http.Request{httpsReq}); err == nil {
		t.Fatal("expected https->http redirect downgrade to be rejected")
	}
	httpPrev, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1/a", nil)
	httpNext, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1/b", nil)
	if err := client.CheckRedirect(httpNext, []*http.Request{httpPrev}); err != nil {
		t.Fatalf("expected http->http redirect to be allowed: %v", err)
	}
}
