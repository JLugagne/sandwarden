package update

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// goos and goarch are overridable in tests so the platform-specific install
// paths can be exercised on any host.
var goos, goarch = runtime.GOOS, runtime.GOARCH

// versionTag accepts release tags such as v0.4.0 or v1.0.0-rc.1; anything else
// would be spliced into the download URL unchecked.
var versionTag = regexp.MustCompile(`^v[0-9][0-9A-Za-z.+-]*$`)

// maxArchiveSize caps the downloaded release archive.
const maxArchiveSize = 512 << 20

// maxExtractedSize caps total uncompressed bytes written while extracting an
// archive. Overridable in tests.
var maxExtractedSize int64 = 1 << 30

// maxChecksumsSize caps the downloaded checksums.txt file. Overridable in tests.
var maxChecksumsSize int64 = 1 << 20

// InstallOptions configures Install.
type InstallOptions struct {
	Channel    string    // "latest" (default when empty), "unstable", or "v..." tag
	Current    string    // running version
	Force      bool      // reinstall even when Current == resolved tag
	CheckOnly  bool      // resolve and report, never download
	Executable string    // path to replace; empty = os.Executable() then filepath.EvalSymlinks
	Log        io.Writer // progress lines; nil = io.Discard
}

// InstallResult describes the outcome of an upgrade.
type InstallResult struct {
	From, To string // current version, resolved target tag
	Path     string // installed path (binary, or the .app bundle on macOS)
	Updated  bool
}

// Install downloads the requested release and replaces the running binary, the
// macOS .app bundle or the running AppImage in place.
func Install(ctx context.Context, opts InstallOptions) (InstallResult, error) {
	log := opts.Log
	if log == nil {
		log = io.Discard
	}
	res := InstallResult{From: opts.Current}

	if err := validatePlatform(); err != nil {
		return res, err
	}

	tag, err := resolveChannel(ctx, opts.Channel, log)
	if err != nil {
		return res, err
	}
	res.To = tag

	if !opts.Force && tag != "unstable" && tag == opts.Current {
		return res, nil
	}
	if opts.CheckOnly {
		return res, nil
	}

	// Resolve the AppImage target once so asset selection and installation
	// agree (and skip AppImage mode when an explicit Executable is given).
	var (
		appImage   string
		isAppImage bool
		exe        string
	)
	if strings.TrimSpace(opts.Executable) == "" {
		appImage, isAppImage = runningAppImage()
	}
	if !isAppImage {
		var resolveErr error
		exe, resolveErr = resolveExecutable(opts.Executable)
		if resolveErr != nil {
			return res, resolveErr
		}
	}
	asset := "sandwarden_" + goos + "_" + goarch + ".tar.gz"
	if isAppImage {
		asset = appImageAsset()
	}
	base := downloadBase(tag)

	tmpDir, err := os.MkdirTemp("", "sandwarden-upgrade-*")
	if err != nil {
		return res, fmt.Errorf("create temporary directory: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	client := newDownloadClient()

	archivePath := filepath.Join(tmpDir, asset)
	sum, err := downloadFile(ctx, client, base+"/"+asset, archivePath, maxArchiveSize)
	if err != nil {
		return res, err
	}

	checksums, err := fetchChecksums(ctx, client, base+"/checksums.txt")
	if err != nil {
		return res, err
	}
	expected, ok := checksums[asset]
	if !ok {
		return res, fmt.Errorf("checksums.txt has no entry for %s", asset)
	}
	if !strings.EqualFold(hex.EncodeToString(sum), expected) {
		return res, fmt.Errorf("checksum mismatch for %s: expected %s, got %s", asset, expected, hex.EncodeToString(sum))
	}

	// An AppImage is a single read-only file: replace it wholesale instead of
	// extracting and swapping the executable inside it.
	if isAppImage {
		if err := installBinary(archivePath, appImage); err != nil {
			return res, err
		}
		res.Path = appImage
		res.Updated = true
		fmt.Fprintf(log, "sandwarden upgraded from %s to %s (%s)\n", opts.Current, tag, appImage)
		return res, nil
	}

	extractDir := filepath.Join(tmpDir, "extract")
	if err := extractArchive(archivePath, extractDir); err != nil {
		return res, err
	}

	if goos == "darwin" {
		if bundle, ok := appBundleFor(exe); ok {
			if err := installBundle(extractDir, bundle); err != nil {
				return res, err
			}
			res.Path = bundle
			res.Updated = true
			fmt.Fprintf(log, "sandwarden upgraded from %s to %s (%s)\n", opts.Current, tag, bundle)
			return res, nil
		}
	}

	src := binarySource(extractDir)
	if err := installBinary(src, exe); err != nil {
		return res, err
	}
	res.Path = exe
	res.Updated = true
	fmt.Fprintf(log, "sandwarden upgraded from %s to %s (%s)\n", opts.Current, tag, exe)
	return res, nil
}

// validatePlatform rejects targets without a published prebuilt archive.
func validatePlatform() error {
	switch goos + "/" + goarch {
	case "linux/amd64", "darwin/arm64":
		return nil
	}
	return fmt.Errorf("prebuilt sandwarden binaries are not available for %s/%s; build from source with 'make build'", goos, goarch)
}

// resolveChannel turns a channel argument into a concrete release tag.
func resolveChannel(ctx context.Context, channel string, log io.Writer) (string, error) {
	channel = strings.TrimSpace(channel)
	if channel == "" {
		channel = "latest"
	}
	switch {
	case channel == "unstable":
		return "unstable", nil
	case versionTag.MatchString(channel) && !strings.Contains(channel, ".."):
		return channel, nil
	case channel == "latest":
		latest, err := fetchLatest(ctx)
		if errors.Is(err, ErrNoStableRelease) {
			fmt.Fprintln(log, "No stable release is published yet; installing the unstable pre-release.")
			return "unstable", nil
		}
		if err != nil {
			return "", err
		}
		return latest.tag, nil
	default:
		return "", fmt.Errorf("unknown channel %q: use latest, unstable, or a version tag", channel)
	}
}

func downloadBase(tag string) string {
	return webBase + "/" + repoOwner + "/" + repoName + "/releases/download/" + tag
}

func newDownloadClient() *http.Client {
	return &http.Client{
		Timeout: 5 * time.Minute,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			prev := via[len(via)-1]
			if strings.EqualFold(prev.URL.Scheme, "https") && strings.EqualFold(req.URL.Scheme, "http") {
				return fmt.Errorf("refusing redirect downgrade from https to http: %s", req.URL)
			}
			if !strings.EqualFold(req.URL.Scheme, "https") && !loopbackHost(req.URL.Hostname()) {
				return fmt.Errorf("refusing redirect to non-HTTPS URL: %s", req.URL)
			}
			return nil
		},
	}
}

func loopbackHost(host string) bool {
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// downloadFile fetches url into dest and returns its SHA-256. The body is
// capped at limit bytes.
func downloadFile(ctx context.Context, client *http.Client, url, dest string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "sandwarden")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("download %s: %s", url, resp.Status)
	}

	f, err := os.Create(dest)
	if err != nil {
		return nil, fmt.Errorf("create %s: %w", dest, err)
	}
	hasher := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(f, hasher), io.LimitReader(resp.Body, limit+1))
	closeErr := f.Close()
	if copyErr != nil {
		return nil, fmt.Errorf("download %s: %w", url, copyErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("write %s: %w", dest, closeErr)
	}
	if written > limit {
		return nil, fmt.Errorf("download %s: archive exceeds the %d MiB limit", url, limit>>20)
	}
	return hasher.Sum(nil), nil
}

// fetchChecksums downloads checksums.txt and indexes it by file name.
func fetchChecksums(ctx context.Context, client *http.Client, url string) (map[string]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "sandwarden")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("download %s: %s", url, resp.Status)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxChecksumsSize+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", url, err)
	}
	if int64(len(raw)) > maxChecksumsSize {
		return nil, fmt.Errorf("download %s: checksums file exceeds the %d byte limit", url, maxChecksumsSize)
	}
	entries := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		entries[name] = fields[0]
	}
	return entries, nil
}

// expectedRoots lists the top-level paths allowed in an archive for the target
// platform.
func expectedRoots() []string {
	if goos == "darwin" {
		return []string{"sandwarden.app", "README.md"}
	}
	return []string{"sandwarden", "README.md"}
}

// extractArchive unpacks a release archive into dest, rejecting any entry that
// could escape the destination or that is not a regular file or directory.
func extractArchive(archivePath, dest string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return fmt.Errorf("open archive: %w", err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("read archive: %w", err)
	}
	defer gz.Close()

	roots := expectedRoots()
	remaining := maxExtractedSize
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read archive: %w", err)
		}

		name, err := safeName(hdr.Name, roots)
		if err != nil {
			return err
		}
		if name == "README.md" {
			continue
		}
		target := filepath.Join(dest, filepath.FromSlash(name))

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return fmt.Errorf("create directory %s: %w", name, err)
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return fmt.Errorf("create directory for %s: %w", name, err)
			}
			if err := writeEntry(target, tr, os.FileMode(hdr.Mode).Perm()&0o755, &remaining); err != nil {
				return err
			}
		default:
			return fmt.Errorf("archive contains an unsupported entry %q", hdr.Name)
		}
	}
}

// safeName validates an archive entry name and returns it in clean slash form.
func safeName(raw string, roots []string) (string, error) {
	if raw == "" {
		return "", errors.New("archive contains an entry with an empty name")
	}
	if path.IsAbs(raw) {
		return "", fmt.Errorf("archive contains an absolute path %q", raw)
	}
	clean := path.Clean(raw)
	if clean == ".." || strings.HasPrefix(clean, "../") || clean == "." {
		return "", fmt.Errorf("archive contains an unsafe path %q", raw)
	}
	for _, root := range roots {
		if clean == root || strings.HasPrefix(clean, root+"/") {
			return clean, nil
		}
	}
	return "", fmt.Errorf("archive contains an unexpected path %q", raw)
}

func writeEntry(target string, r io.Reader, mode os.FileMode, remaining *int64) error {
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return fmt.Errorf("create %s: %w", target, err)
	}
	n, err := io.Copy(out, io.LimitReader(r, *remaining+1))
	if err != nil {
		_ = out.Close()
		_ = os.Remove(target)
		return fmt.Errorf("write %s: %w", target, err)
	}
	if n > *remaining {
		_ = out.Close()
		_ = os.Remove(target)
		return fmt.Errorf("archive exceeds maximum extracted size of %d bytes", maxExtractedSize)
	}
	*remaining -= n
	if err := out.Close(); err != nil {
		return fmt.Errorf("write %s: %w", target, err)
	}
	return nil
}

// resolveExecutable returns the binary path to replace.
func resolveExecutable(explicit string) (string, error) {
	if strings.TrimSpace(explicit) != "" {
		return explicit, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("resolve sandwarden executable: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return exe, nil
}

// binarySource is the path of the new binary inside the extraction directory.
func binarySource(extractDir string) string {
	if goos == "darwin" {
		return filepath.Join(extractDir, "sandwarden.app", "Contents", "MacOS", "sandwarden")
	}
	return filepath.Join(extractDir, "sandwarden")
}

// appBundleFor reports the .app bundle containing exe when it sits at
// <bundle>.app/Contents/MacOS/<name>.
func appBundleFor(exe string) (string, bool) {
	macosDir := filepath.Dir(exe)
	if filepath.Base(macosDir) != "MacOS" {
		return "", false
	}
	contents := filepath.Dir(macosDir)
	if filepath.Base(contents) != "Contents" {
		return "", false
	}
	bundle := filepath.Dir(contents)
	if !strings.HasSuffix(bundle, ".app") {
		return "", false
	}
	return bundle, true
}

// installBinary atomically replaces target with src.
func installBinary(src, target string) error {
	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, ".sandwarden-upgrade-*")
	if err != nil {
		return writeError(dir, err)
	}
	tmpName := tmp.Name()
	fail := func(err error) error {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return writeError(dir, err)
	}

	in, err := os.Open(src)
	if err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	_, copyErr := io.Copy(tmp, in)
	closeInErr := in.Close()
	if copyErr != nil {
		return fail(copyErr)
	}
	if closeInErr != nil {
		return fail(closeInErr)
	}
	if err := tmp.Chmod(0o755); err != nil {
		return fail(err)
	}
	if err := tmp.Sync(); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		_ = os.Remove(tmpName)
		return writeError(dir, err)
	}
	return nil
}

// writeError adds an actionable hint to permission failures.
func writeError(dir string, err error) error {
	if errors.Is(err, fs.ErrPermission) {
		return fmt.Errorf("cannot write %s: re-run with sufficient permissions: %w", dir, err)
	}
	return err
}

// installBundle swaps the extracted sandwarden.app into the bundle's parent.
func installBundle(extractDir, bundle string) error {
	parent := filepath.Dir(bundle)
	base := filepath.Base(bundle)
	newApp := filepath.Join(extractDir, "sandwarden.app")

	newStage, err := uniqueSibling(bundle, ".new-")
	if err != nil {
		return writeError(parent, err)
	}
	newPath := filepath.Join(newStage, base)
	if err := movePath(newApp, newPath); err != nil {
		_ = os.RemoveAll(newStage)
		return writeError(parent, err)
	}

	oldStage, err := uniqueSibling(bundle, ".old-")
	if err != nil {
		_ = os.RemoveAll(newStage)
		return writeError(parent, err)
	}
	oldPath := filepath.Join(oldStage, base)
	if err := os.Rename(bundle, oldPath); err != nil {
		_ = os.RemoveAll(newStage)
		_ = os.RemoveAll(oldStage)
		return writeError(parent, err)
	}
	if err := os.Rename(newPath, bundle); err != nil {
		_ = os.RemoveAll(newStage)
		if rbErr := os.Rename(oldPath, bundle); rbErr != nil {
			return writeError(parent, fmt.Errorf("install bundle: %w (rollback failed; previous bundle remains at %s: %v)", err, oldPath, rbErr))
		}
		_ = os.RemoveAll(oldStage)
		return writeError(parent, err)
	}
	_ = os.RemoveAll(newStage)
	_ = os.RemoveAll(oldStage)
	return nil
}

// uniqueSibling reserves a unique staging directory next to base with the given infix.
func uniqueSibling(base, infix string) (string, error) {
	dir := filepath.Dir(base)
	return os.MkdirTemp(dir, filepath.Base(base)+infix+"*")
}

// movePath renames src to dst, falling back to a recursive copy when the two
// live on different devices.
func movePath(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	if err := copyTree(src, dst); err != nil {
		return err
	}
	return os.RemoveAll(src)
}

func copyTree(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return copyFile(src, dst, info.Mode().Perm())
	}
	if err := os.MkdirAll(dst, info.Mode().Perm()&0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := copyTree(filepath.Join(src, entry.Name()), filepath.Join(dst, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
