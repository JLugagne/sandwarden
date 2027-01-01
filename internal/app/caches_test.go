package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/JLugagne/sandwarden/internal/sbx"
)

func TestCreateCacheExpandsHome(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skipf("no home directory: %v", err)
	}
	ctx := context.Background()
	a, _ := newTestApp(t, "box")
	newFakeSbx(t)

	cache, err := a.CreateCache(ctx, CacheInput{
		Name:       "go-mod",
		HostPath:   "~/go/pkg/mod",
		TargetPath: "/home/agent/go/pkg/mod",
		AutoAttach: true,
		Enabled:    true,
	})
	if err != nil {
		t.Fatalf("CreateCache with a ~ path must succeed: %v", err)
	}
	if want := filepath.Join(home, "go/pkg/mod"); cache.App.HostPath != want {
		t.Fatalf("host path = %q, want %q", cache.App.HostPath, want)
	}

	if err := a.AddMountAt(ctx, "box", "~/src", "/src", true); err != nil {
		t.Fatalf("AddMountAt with a ~ path must succeed: %v", err)
	}
	cfg, ok := a.Fleet.SandboxByName("box")
	if !ok {
		t.Fatal("sandbox config missing")
	}
	if want := filepath.Join(home, "src"); cfg.App.Mounts[0].HostPath != want {
		t.Fatalf("mount host path = %q, want %q", cfg.App.Mounts[0].HostPath, want)
	}
}

// TestCreateSandboxAttachesAutoCaches reproduces the reported bug: a cache
// with auto-attach set is not attached to a freshly created sandbox.
func TestCreateSandboxAttachesAutoCaches(t *testing.T) {
	ctx := context.Background()
	a, _ := newTestApp(t)
	fake := newFakeSbx(t)

	cache, err := a.CreateCache(ctx, CacheInput{
		Name:       "go-build",
		HostPath:   t.TempDir(),
		TargetPath: "/home/agent/.cache/go-build",
		AutoAttach: true,
		Enabled:    true,
	})
	if err != nil {
		t.Fatalf("CreateCache: %v", err)
	}

	req := CreateRequest{
		Opts:         sbx.CreateOptions{Agent: "codex", Name: "box"},
		AttachCaches: true,
	}
	var out bytes.Buffer
	if err := a.CreateSandbox(ctx, req, &out); err != nil {
		t.Fatalf("CreateSandbox: %v", err)
	}

	cfg, ok := a.Fleet.SandboxByName("box")
	if !ok {
		t.Fatalf("sandbox config missing; output: %s", out.String())
	}
	if !slices.Contains(cfg.App.Caches, cache.Slug) {
		t.Fatalf("sandbox caches = %v, want auto-attach cache %q attached; output: %s", cfg.App.Caches, cache.Slug, out.String())
	}
	if mounts := fake.mounts(t, "box"); !hasMount(mounts, cache.App.HostPath, cache.App.TargetPath, false) {
		t.Fatalf("sandbox mounts = %v, want auto-attach cache mounted; output: %s", mounts, out.String())
	}
}

func TestUpdateCacheDisableUnmountsAndNotifies(t *testing.T) {
	ctx := context.Background()
	a, _ := newTestApp(t, "box")
	fake := newFakeSbx(t)
	host := t.TempDir()
	seedBareSandbox(t, a)

	cache, err := a.CreateCache(ctx, CacheInput{Name: "npm", HostPath: host, TargetPath: "/npm", Enabled: true})
	if err != nil {
		t.Fatalf("CreateCache: %v", err)
	}
	if err := a.AssignCache(ctx, "box", cache.Slug); err != nil {
		t.Fatalf("AssignCache: %v", err)
	}
	if !hasMount(fake.mounts(t, "box"), host, "/npm", false) {
		t.Fatalf("expected cache mounted: %+v", fake.mounts(t, "box"))
	}

	events, unsub := a.Hub.Subscribe()
	defer unsub()

	if _, err := a.UpdateCache(ctx, cache.Slug, CacheInput{Name: "npm", HostPath: host, TargetPath: "/npm", Enabled: false}); err != nil {
		t.Fatalf("UpdateCache disable: %v", err)
	}
	if hasMount(fake.mounts(t, "box"), host, "/npm", false) {
		t.Fatalf("disabled cache remained mounted: %+v", fake.mounts(t, "box"))
	}
	waitForTopic(t, events, TopicSandbox("box"))
}

func TestDeleteCacheScrubsProfiles(t *testing.T) {
	ctx := context.Background()
	a, _ := newTestApp(t, "box")
	newFakeSbx(t)
	host := t.TempDir()

	cache, err := a.CreateCache(ctx, CacheInput{Name: "pip", HostPath: host, TargetPath: "/pip", Enabled: true})
	if err != nil {
		t.Fatalf("CreateCache: %v", err)
	}
	if _, err := a.CreateProfile(ctx, "Py", "", false, false); err != nil {
		t.Fatalf("CreateProfile: %v", err)
	}
	if err := a.AddProfileCache(ctx, "py", cache.Slug); err != nil {
		t.Fatalf("AddProfileCache: %v", err)
	}
	if err := a.DeleteCache(ctx, cache.Slug); err != nil {
		t.Fatalf("DeleteCache: %v", err)
	}
	p, ok := a.Fleet.Profile("py")
	if !ok {
		t.Fatal("profile missing")
	}
	if slices.Contains(p.App.Caches, cache.Slug) {
		t.Fatalf("deleted cache remained in profile: %v", p.App.Caches)
	}
}

func TestUnassignCacheKeepsProfileCacheMounted(t *testing.T) {
	ctx := context.Background()
	a, _ := newTestApp(t, "box")
	fake := newFakeSbx(t)
	host := t.TempDir()
	seedBareSandbox(t, a)

	cache, err := a.CreateCache(ctx, CacheInput{Name: "cargo", HostPath: host, TargetPath: "/cargo", Enabled: true})
	if err != nil {
		t.Fatalf("CreateCache: %v", err)
	}
	if _, err := a.CreateProfile(ctx, "Rust", "", false, true); err != nil {
		t.Fatalf("CreateProfile: %v", err)
	}
	if err := a.AddProfileCache(ctx, "rust", cache.Slug); err != nil {
		t.Fatalf("AddProfileCache: %v", err)
	}
	if err := a.AssignCache(ctx, "box", cache.Slug); err != nil {
		t.Fatalf("AssignCache: %v", err)
	}
	if err := a.UnassignCache(ctx, "box", cache.Slug); err != nil {
		t.Fatalf("UnassignCache: %v", err)
	}
	if !hasMount(fake.mounts(t, "box"), host, "/cargo", false) {
		t.Fatalf("profile-provided cache was unmounted on direct unassign: %+v", fake.mounts(t, "box"))
	}
}

func TestAssignCacheSkipsDisabledAndFixesDrift(t *testing.T) {
	ctx := context.Background()
	a, _ := newTestApp(t, "box")
	fake := newFakeSbx(t)
	host := t.TempDir()
	seedBareSandbox(t, a)

	disabled, err := a.CreateCache(ctx, CacheInput{Name: "off", HostPath: host, TargetPath: "/off", Enabled: false})
	if err != nil {
		t.Fatalf("CreateCache disabled: %v", err)
	}
	if err := a.AssignCache(ctx, "box", disabled.Slug); err != nil {
		t.Fatalf("AssignCache disabled: %v", err)
	}
	if hasMount(fake.mounts(t, "box"), host, "/off", false) {
		t.Fatalf("disabled cache was mounted: %+v", fake.mounts(t, "box"))
	}

	ro, err := a.CreateCache(ctx, CacheInput{Name: "rocache", HostPath: host, TargetPath: "/ro", ReadOnly: true, Enabled: true})
	if err != nil {
		t.Fatalf("CreateCache ro: %v", err)
	}
	if err := os.WriteFile(fake.state, []byte("box\x1f"+host+"\x1f/ro\x1f0\n"), 0o644); err != nil {
		t.Fatalf("seed drifted mount: %v", err)
	}
	if err := a.AssignCache(ctx, "box", ro.Slug); err != nil {
		t.Fatalf("AssignCache ro: %v", err)
	}
	if !hasMount(fake.mounts(t, "box"), host, "/ro", true) {
		t.Fatalf("expected drifted cache rebound read-only: %+v", fake.mounts(t, "box"))
	}
}
