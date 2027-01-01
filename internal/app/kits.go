package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/JLugagne/sandwarden/internal/fleet"
	"github.com/JLugagne/sandwarden/internal/kits"
	"github.com/JLugagne/sandwarden/internal/sbx"
	"github.com/JLugagne/sandwarden/internal/store"
	"github.com/goccy/go-yaml"
)

// kitSourceMu serializes read-modify-write updates to kit.allowedSources.
var kitSourceMu sync.Mutex

// KitStoreView is a kit repository registration plus its checkout and sync
// state.
type KitStoreView struct {
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Description string `json:"description"`
	URL         string `json:"url"`
	Ref         string `json:"ref"`
	Auth        string `json:"auth"`
	Path        string `json:"path"`
	SyncedAt    string `json:"synced_at"`
	Error       string `json:"error"`
}

// KitItemView is one catalog kit with the reference usable at create time and
// its parsed spec for the detail view.
type KitItemView struct {
	store.KitItem
	StoreName string      `json:"store_name"`
	Ref       string      `json:"ref"`
	Spec      sbx.KitSpec `json:"spec"`
}

// KitValidation is the verdict of `sbx kit validate`.
type KitValidation struct {
	OK     bool   `json:"ok"`
	Output string `json:"output"`
}

// ListKitStores returns every registered kit repository.
func (a *App) ListKitStores(ctx context.Context) ([]KitStoreView, error) {
	states, err := a.Store.StoreStates(ctx, string(fleet.StoreKits))
	if err != nil {
		return nil, err
	}
	stores := a.Fleet.Stores(fleet.StoreKits)
	out := make([]KitStoreView, 0, len(stores))
	for _, reg := range stores {
		out = append(out, kitStoreView(*reg, states[reg.Slug]))
	}
	return out, nil
}

// CreateKitStore registers a kit repository, checks it out and discovers its
// kits.
func (a *App) CreateKitStore(ctx context.Context, input StoreInput) (KitStoreView, error) {
	if err := validateStoreInput(input); err != nil {
		return KitStoreView{}, err
	}
	reg, err := a.Fleet.CreateStore(fleet.StoreReg{
		Kind:        fleet.StoreKits,
		Name:        strings.TrimSpace(input.Name),
		Description: strings.TrimSpace(input.Description),
		URL:         strings.TrimSpace(input.URL),
		Ref:         strings.TrimSpace(input.Ref),
		Auth:        strings.TrimSpace(input.Auth),
	})
	if err != nil {
		return KitStoreView{}, err
	}
	_, _ = a.syncKitStore(ctx, reg)
	a.Notify(TopicKits)
	return a.kitStoreView(ctx, *reg), nil
}

// UpdateKitStore rewrites a registration and re-syncs when the source
// changed.
func (a *App) UpdateKitStore(ctx context.Context, slug string, input StoreInput) (KitStoreView, error) {
	if err := validateStoreInput(input); err != nil {
		return KitStoreView{}, err
	}
	reg, ok := a.Fleet.Store(fleet.StoreKits, slug)
	if !ok {
		return KitStoreView{}, store.ErrNotFound
	}
	changed := reg.URL != strings.TrimSpace(input.URL) || reg.Ref != strings.TrimSpace(input.Ref) || reg.Auth != strings.TrimSpace(input.Auth)
	reg.Name = strings.TrimSpace(input.Name)
	reg.Description = strings.TrimSpace(input.Description)
	reg.URL = strings.TrimSpace(input.URL)
	reg.Ref = strings.TrimSpace(input.Ref)
	reg.Auth = strings.TrimSpace(input.Auth)
	if err := a.Fleet.SaveStore(reg); err != nil {
		return KitStoreView{}, err
	}
	if changed {
		_, _ = a.syncKitStore(ctx, reg)
	}
	a.Notify(TopicKits)
	return a.kitStoreView(ctx, *reg), nil
}

// DeleteKitStore forgets a repository, its checkout and its catalog.
func (a *App) DeleteKitStore(ctx context.Context, slug string) error {
	reg, ok := a.Fleet.Store(fleet.StoreKits, slug)
	if !ok {
		return store.ErrNotFound
	}
	var errs []error
	if err := a.Store.DeleteStoreCatalog(ctx, string(fleet.StoreKits), slug); err != nil {
		errs = append(errs, err)
	}
	if err := a.Store.DeleteStoreState(ctx, string(fleet.StoreKits), slug); err != nil {
		errs = append(errs, err)
	}
	if err := os.RemoveAll(storeCheckoutPath(fleet.StoreKits, reg.Slug)); err != nil {
		errs = append(errs, err)
	}
	if len(errs) == 0 {
		if err := a.Fleet.DeleteStore(fleet.StoreKits, slug); err != nil {
			errs = append(errs, err)
		}
	}
	a.Notify(TopicKits)
	return errors.Join(errs...)
}

// RefreshKitStore re-runs the checkout and discovery.
func (a *App) RefreshKitStore(ctx context.Context, slug string) (KitStoreView, error) {
	reg, ok := a.Fleet.Store(fleet.StoreKits, slug)
	if !ok {
		return KitStoreView{}, store.ErrNotFound
	}
	_, err := a.syncKitStore(ctx, reg)
	a.Notify(TopicKits)
	return a.kitStoreView(ctx, *reg), err
}

// ListKitItems returns the discovered kits of one store, or of every store
// when storeSlug is empty.
func (a *App) ListKitItems(ctx context.Context, storeSlug string) ([]KitItemView, error) {
	items, err := a.Store.ListKitItems(ctx, storeSlug)
	if err != nil {
		return nil, err
	}
	out := make([]KitItemView, 0, len(items))
	for _, item := range items {
		view := KitItemView{KitItem: item}
		if reg, ok := a.Fleet.Store(fleet.StoreKits, item.Store); ok {
			view.StoreName = reg.Name
			view.Ref = kitReference(*reg, item.RelPath)
		}
		if strings.TrimSpace(item.Spec) != "" {
			_ = json.Unmarshal([]byte(item.Spec), &view.Spec)
		}
		out = append(out, view)
	}
	return out, nil
}

// KitValidate runs `sbx kit validate` over one catalog kit.
func (a *App) KitValidate(ctx context.Context, storeSlug, name string) (KitValidation, error) {
	item, err := a.Store.GetKitItem(ctx, storeSlug, name)
	if err != nil {
		return KitValidation{}, err
	}
	reg, ok := a.Fleet.Store(fleet.StoreKits, storeSlug)
	if !ok {
		return KitValidation{}, fmt.Errorf("kit store %q not found", storeSlug)
	}
	base := storeCheckoutPath(fleet.StoreKits, reg.Slug)
	if _, ok := safeKitJoin(base, item.RelPath); !ok {
		return KitValidation{}, fmt.Errorf("invalid kit path %q", item.RelPath)
	}
	dir, ok := safeExistingKitDir(base, item.RelPath)
	if !ok {
		return KitValidation{}, fmt.Errorf("kit path %q escapes store checkout or is missing", item.RelPath)
	}
	output, err := a.Sbx.KitValidate(ctx, dir)
	if err != nil {
		return KitValidation{OK: false, Output: err.Error()}, nil
	}
	return KitValidation{OK: true, Output: output}, nil
}

func (a *App) syncKitStore(ctx context.Context, reg *fleet.StoreReg) (*fleet.StoreReg, error) {
	path := storeCheckoutPath(fleet.StoreKits, reg.Slug)
	if err := kits.Checkout(ctx, path, reg.URL, reg.Ref, kits.Auth(reg.Auth)); err != nil {
		_ = a.Store.SetStoreSync(ctx, string(fleet.StoreKits), reg.Slug, "", err.Error())
		return reg, err
	}
	candidates, err := kits.Discover(path)
	if err != nil {
		_ = a.Store.SetStoreSync(ctx, string(fleet.StoreKits), reg.Slug, "", err.Error())
		return reg, err
	}
	items := make([]store.KitItem, 0, len(candidates))
	skipped := 0
	var firstSkip error
	for _, candidate := range candidates {
		candidateDir := filepath.Join(path, filepath.FromSlash(candidate.RelPath))
		var spec sbx.KitSpec
		if candidate.SchemaVersion == kits.SchemaVersionV3 {
			// A v3 descriptor is parsed locally: stable sbx builds predate v3
			// support, and even an RC/nightly `kit inspect` output is shaped for
			// the v2 catalog fields. The descriptor is plain YAML in the checkout.
			parsed, parseErr := parseKitSpec(candidateDir)
			if parseErr != nil {
				skipped++
				if firstSkip == nil {
					firstSkip = fmt.Errorf("%s: %w", candidate.RelPath, parseErr)
				}
				continue
			}
			spec = parsed
		} else {
			inspected, err := a.Sbx.KitInspect(ctx, candidateDir)
			if err != nil {
				// `sbx kit inspect` refuses a kit with an unset required argument, but
				// its spec.yaml is still valid and can be parsed directly. Any other
				// failure means the kit is broken: skip it and keep the CLI error.
				if !kitInspectNeedsArgs(err) {
					skipped++
					if firstSkip == nil {
						firstSkip = fmt.Errorf("%s: %w", candidate.RelPath, err)
					}
					continue
				}
				parsed, parseErr := parseKitSpec(candidateDir)
				if parseErr != nil {
					skipped++
					if firstSkip == nil {
						firstSkip = fmt.Errorf("%s: %w", candidate.RelPath, err)
					}
					continue
				}
				inspected = parsed
			}
			spec = inspected
		}
		raw, err := json.Marshal(spec)
		if err != nil {
			_ = a.Store.SetStoreSync(ctx, string(fleet.StoreKits), reg.Slug, "", err.Error())
			return reg, err
		}
		name := strings.TrimSpace(spec.Name)
		if name == "" {
			name = candidate.Name
		}
		kind := strings.TrimSpace(spec.Kind)
		if kind == "" {
			kind = "mixin"
		}
		items = append(items, store.KitItem{
			Store:         reg.Slug,
			Kind:          kind,
			Name:          name,
			DisplayName:   spec.DisplayName,
			Description:   spec.Description,
			Version:       spec.Version,
			Image:         spec.Sandbox.Image,
			RequiresAgent: spec.Requires.Agent,
			RelPath:       candidate.RelPath,
			Spec:          string(raw),
		})
	}
	if len(candidates) > 0 && len(items) == 0 {
		syncErr := fmt.Errorf("%d kit(s) skipped: %s", skipped, firstSkip)
		_ = a.Store.SetStoreSync(ctx, string(fleet.StoreKits), reg.Slug, "", syncErr.Error())
		return reg, syncErr
	}
	if err := a.Store.ReplaceKitItems(ctx, reg.Slug, items); err != nil {
		_ = a.Store.SetStoreSync(ctx, string(fleet.StoreKits), reg.Slug, "", err.Error())
		return reg, err
	}
	var syncErr error
	if skipped > 0 {
		syncErr = fmt.Errorf("%d kit(s) skipped: %s", skipped, firstSkip)
	}
	allowErr := a.allowKitSource(ctx, reg.URL)
	if allowErr != nil {
		if syncErr == nil {
			syncErr = allowErr
		} else {
			syncErr = fmt.Errorf("%w; %v", syncErr, allowErr)
		}
	}
	message := ""
	if syncErr != nil {
		message = syncErr.Error()
	}
	if err := a.Store.SetStoreSync(ctx, string(fleet.StoreKits), reg.Slug, time.Now().UTC().Format(time.RFC3339), message); err != nil {
		return reg, err
	}
	if allowErr != nil {
		return reg, allowErr
	}
	return reg, nil
}

// kitInspectNeedsArgs reports whether a `sbx kit inspect` failure is the
// "required argument not supplied" case, the only one a direct spec.yaml parse
// can answer. sbx prints, for a kit whose spec declares a required argument:
//
//	ERROR: kit "<dir>" requires an argument:
//
//	  repo  spec.yaml:7  GitHub repository to clone
//
//	Supply it and re-run:
//	  --kit-arg repo=<value>
//
// The matcher stays narrow on purpose: an invalid manifest (or any other
// failure) must be surfaced, not papered over by parsing the spec locally.
func kitInspectNeedsArgs(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "requires an argument") && strings.Contains(msg, "--kit-arg")
}

// parseKitSpec reads the kit descriptor directly from a local checkout: a v2
// spec.yaml or a v3 <kit>.yaml / comment descriptor. v3 is parsed locally so
// schema-v3 repos still list on sbx builds that do not know the format yet.
func parseKitSpec(dir string) (sbx.KitSpec, error) {
	desc, ok := kits.FindDescriptor(dir)
	if !ok {
		return sbx.KitSpec{}, fmt.Errorf("no kit descriptor found in %s", dir)
	}
	if desc.SchemaVersion == kits.SchemaVersionV3 {
		path := filepath.Join(dir, desc.File)
		data, err := kits.ReadDescriptor(path)
		if err != nil {
			return sbx.KitSpec{}, fmt.Errorf("read %s: %w", desc.File, err)
		}
		return parseV3KitSpec(data, filepath.Base(filepath.Clean(dir)))
	}
	return parseV2KitSpec(filepath.Join(dir, "spec.yaml"))
}

// parseV2KitSpec reads spec.yaml directly when sbx kit inspect fails (such as
// when a kit requires runtime arguments like --kit-arg repo=...).
func parseV2KitSpec(specPath string) (sbx.KitSpec, error) {
	data, err := os.ReadFile(specPath)
	if err != nil {
		return sbx.KitSpec{}, err
	}
	var rawMap map[string]any
	if err := yaml.Unmarshal(data, &rawMap); err != nil {
		return sbx.KitSpec{}, fmt.Errorf("parse spec.yaml: %w", err)
	}
	if rawMap == nil {
		rawMap = make(map[string]any)
	}
	// Normalize args -> arguments if arguments is not populated
	if rawMap["arguments"] == nil && rawMap["args"] != nil {
		rawMap["arguments"] = rawMap["args"]
	}
	// Normalize network permissions if allowedDomains is used instead of allow
	if perms, ok := rawMap["permissions"].(map[string]any); ok {
		if net, ok := perms["network"].(map[string]any); ok {
			if net["allow"] == nil && net["allowedDomains"] != nil {
				net["allow"] = net["allowedDomains"]
			}
		}
	}
	jsonBytes, err := json.Marshal(rawMap)
	if err != nil {
		return sbx.KitSpec{}, fmt.Errorf("marshal kit spec JSON: %w", err)
	}
	var spec sbx.KitSpec
	if err := json.Unmarshal(jsonBytes, &spec); err != nil {
		return sbx.KitSpec{}, fmt.Errorf("decode kit spec: %w", err)
	}
	return spec, nil
}

func (a *App) kitStoreView(ctx context.Context, reg fleet.StoreReg) KitStoreView {
	states, _ := a.Store.StoreStates(ctx, string(fleet.StoreKits))
	return kitStoreView(reg, states[reg.Slug])
}

func kitStoreView(reg fleet.StoreReg, state store.StoreState) KitStoreView {
	return KitStoreView{
		Slug:        reg.Slug,
		Name:        reg.Name,
		Description: reg.Description,
		URL:         reg.URL,
		Ref:         reg.Ref,
		Auth:        reg.Auth,
		Path:        storeCheckoutPath(fleet.StoreKits, reg.Slug),
		SyncedAt:    state.SyncedAt,
		Error:       state.Error,
	}
}

const kitAllowedSourcesKey = "kit.allowedSources"

// allowKitSource merges a repository's host and path prefix into the sbx
// kit.allowedSources setting.
func (a *App) allowKitSource(ctx context.Context, rawURL string) error {
	source := kitSourcePrefix(rawURL)
	if source == "" {
		return nil
	}
	kitSourceMu.Lock()
	defer kitSourceMu.Unlock()
	current, err := a.Sbx.SettingsGet(ctx, kitAllowedSourcesKey)
	if err != nil {
		return fmt.Errorf("read %s: %w", kitAllowedSourcesKey, err)
	}
	var allowed []string
	if strings.TrimSpace(current) != "" {
		if err := json.Unmarshal([]byte(current), &allowed); err != nil {
			return fmt.Errorf("parse %s: %w", kitAllowedSourcesKey, err)
		}
	}
	for _, entry := range allowed {
		if kitSourceAllowed(entry, source) {
			return nil
		}
	}
	allowed = append(allowed, source)
	merged, err := json.Marshal(allowed)
	if err != nil {
		return fmt.Errorf("encode %s: %w", kitAllowedSourcesKey, err)
	}
	if err := a.Sbx.SettingsSet(ctx, kitAllowedSourcesKey, string(merged)); err != nil {
		return fmt.Errorf("allow kit source %s: %w", source, err)
	}
	return nil
}

// kitReference is the reference sbx receives for a catalog kit: the directory
// of the local checkout sandwarden already maintains. A `git+…` reference would
// make sbx clone the repository a second time, on its own, prompting for the
// ssh key passphrase for a tree that is already on disk.
func kitReference(reg fleet.StoreReg, relPath string) string {
	dir := storeCheckoutPath(fleet.StoreKits, reg.Slug)
	resolved, ok := safeKitJoin(dir, relPath)
	if !ok {
		return ""
	}
	if realBase, err := filepath.EvalSymlinks(dir); err == nil {
		if realResolved, err := filepath.EvalSymlinks(resolved); err == nil {
			rel, err := filepath.Rel(realBase, realResolved)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
				return ""
			}
		}
	}
	return resolved
}

// resolveKitRef maps a `git+…#dir=…` reference to the checkout of the
// registered kit store that owns the repository, so references recorded before
// sandwarden kept kits local — or typed by hand — are applied from disk too.
// The reference is returned unchanged when no store matches, the fragment ref
// disagrees, the path escapes the checkout, or its checkout is gone, which
// restores the previous remote behaviour rather than handing sbx a path that
// does not exist or lies outside the store.
func (a *App) resolveKitRef(ref string) string {
	ref = strings.TrimSpace(ref)
	if !strings.HasPrefix(ref, "git+") {
		return ref
	}
	target, relPath, gitRef := splitKitRef(ref)
	source := kitSourcePrefix(target)
	if source == "" {
		return ref
	}
	for _, reg := range a.Fleet.Stores(fleet.StoreKits) {
		if reg == nil || kitSourcePrefix(reg.URL) != source {
			continue
		}
		if gitRef != "" && strings.TrimSpace(reg.Ref) != gitRef {
			continue
		}
		base := storeCheckoutPath(fleet.StoreKits, reg.Slug)
		if local, ok := safeExistingKitDir(base, relPath); ok {
			return local
		}
	}
	return ref
}

// resolveKitRefs applies resolveKitRef to a whole kit list.
func (a *App) resolveKitRefs(refs []string) []string {
	if len(refs) == 0 {
		return refs
	}
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		out = append(out, a.resolveKitRef(ref))
	}
	return out
}

// splitKitRef separates a `git+<url>#dir=<path>&ref=<rev>` reference into its
// repository URL, kit directory inside it, and optional revision.
func splitKitRef(ref string) (target, relPath, gitRef string) {
	raw := strings.TrimPrefix(strings.TrimSpace(ref), "git+")
	target, fragment, _ := strings.Cut(raw, "#")
	for _, param := range strings.Split(fragment, "&") {
		if dir, ok := strings.CutPrefix(param, "dir="); ok {
			relPath = dir
		} else if rev, ok := strings.CutPrefix(param, "ref="); ok {
			gitRef = strings.TrimSpace(rev)
		}
	}
	return target, relPath, gitRef
}

// safeKitJoin joins relPath onto baseDir while rejecting absolute paths and
// parent-directory traversal.
func safeKitJoin(baseDir, relPath string) (string, bool) {
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return "", false
	}
	raw := strings.TrimSpace(relPath)
	rawSlash := strings.ReplaceAll(raw, "\\", "/")
	if rawSlash == "" || rawSlash == "." {
		return absBase, true
	}
	if strings.HasPrefix(rawSlash, "/") || filepath.IsAbs(raw) {
		return "", false
	}
	for _, seg := range strings.Split(rawSlash, "/") {
		if seg == ".." {
			return "", false
		}
	}
	cleaned := filepath.Clean(filepath.FromSlash(rawSlash))
	if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) || filepath.IsAbs(cleaned) {
		return "", false
	}
	resolved := filepath.Join(absBase, cleaned)
	rel, err := filepath.Rel(absBase, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return resolved, true
}

// safeExistingKitDir verifies that relPath resolves to an existing directory
// inside baseDir even after resolving symlinks.
func safeExistingKitDir(baseDir, relPath string) (string, bool) {
	resolved, ok := safeKitJoin(baseDir, relPath)
	if !ok {
		return "", false
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		return "", false
	}
	realBase, err := filepath.EvalSymlinks(baseDir)
	if err != nil {
		return "", false
	}
	realResolved, err := filepath.EvalSymlinks(resolved)
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(realBase, realResolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return resolved, true
}

// kitSourcePrefix reduces a repository URL to the host and path prefix
// allowed in the sandboxd setting.
func kitSourcePrefix(rawURL string) string {
	raw := strings.TrimSpace(rawURL)
	raw = strings.TrimPrefix(raw, "git+")
	if raw == "" {
		return ""
	}
	var host, path string
	if strings.Contains(raw, "://") {
		parsed, err := url.Parse(raw)
		if err != nil {
			return ""
		}
		host, path = parsed.Hostname(), parsed.Path
	} else {
		rest := raw
		if at := strings.Index(rest, "@"); at >= 0 {
			rest = rest[at+1:]
		}
		colon := strings.Index(rest, ":")
		if colon < 0 {
			return ""
		}
		host, path = rest[:colon], rest[colon+1:]
	}
	if host == "" {
		return ""
	}
	host = strings.ToLower(host)
	path = strings.Trim(strings.TrimSuffix(path, ".git"), "/")
	if path == "" {
		return host
	}
	return host + "/" + path
}

func kitSourceAllowed(entry, source string) bool {
	entry = strings.ToLower(strings.Trim(strings.TrimSpace(entry), "/"))
	if entry == "" {
		return false
	}
	if entry == "*" {
		return true
	}
	source = strings.ToLower(source)
	return source == entry || strings.HasPrefix(source, entry+"/")
}
