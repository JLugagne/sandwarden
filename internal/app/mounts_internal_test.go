package app

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/JLugagne/sandwarden/internal/fleet"
)

func seedBareSandbox(t *testing.T, a *App) {
	t.Helper()
	spec := fleet.NewMixin("")
	spec.DisplayName = "box"
	if _, err := a.Fleet.CreateSandbox("box", spec, fleet.SandboxApp{Sandbox: "box"}); err != nil {
		t.Fatalf("create sandbox: %v", err)
	}
}

// TestConcurrentMountEditsBothSurvive pins that direct mount edits are
// serialized: each one rewrites the whole sidecar, so unlocked edits drop
// each other's mounts.
func TestConcurrentMountEditsBothSurvive(t *testing.T) {
	ctx := context.Background()
	a, _ := newTestApp(t, "box")
	newFakeSbx(t)
	seedBareSandbox(t, a)
	restore := lockWait
	lockWait = time.Minute
	defer func() { lockWait = restore }()
	const edits = 12

	root := t.TempDir()
	start := make(chan struct{})
	errs := make([]error, edits)
	var wg sync.WaitGroup
	for i := range edits {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = a.AddMountAt(ctx, "box", filepath.Join(root, string(rune('a'+i))), "", false)
		}()
	}
	close(start)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("edit %d: %v", i, err)
		}
	}
	fresh, err := fleet.Open(a.Fleet.Dir())
	if err != nil {
		t.Fatalf("reopen fleet: %v", err)
	}
	s, ok := fresh.SandboxByName("box")
	if !ok {
		t.Fatal("sandbox disappeared")
	}
	if got := len(s.App.Mounts); got != edits {
		t.Fatalf("sidecar kept %d of %d concurrent mounts", got, edits)
	}
}

// TestApplyFixesReadOnlyDrift pins that a mount whose declared read-only flag
// differs from the live bind is re-bound with the declared mode.
func TestApplyFixesReadOnlyDrift(t *testing.T) {
	ctx := context.Background()
	a, _ := newTestApp(t, "box")
	fake := newFakeSbx(t)
	host := t.TempDir()
	spec := fleet.NewMixin("")
	spec.DisplayName = "box"
	app := fleet.SandboxApp{Sandbox: "box", Mounts: []fleet.MountRef{{HostPath: host, ReadOnly: true}}}
	if _, err := a.Fleet.CreateSandbox("box", spec, app); err != nil {
		t.Fatalf("create sandbox: %v", err)
	}
	if err := os.WriteFile(fake.state, []byte("box\x1f"+host+"\x1f\x1f0\n"), 0o644); err != nil {
		t.Fatalf("seed live mount: %v", err)
	}

	if _, err := a.Apply(ctx, "box"); err != nil {
		t.Fatalf("apply: %v", err)
	}

	var binds []fakeMount
	for _, m := range fake.mounts(t, "box") {
		if m.host == host {
			binds = append(binds, m)
		}
	}
	if len(binds) != 1 || !binds[0].readOn {
		t.Fatalf("live binds of %s: %+v, want one read-only bind", host, binds)
	}
}

func TestRemoveProfileMountClearsOptOutAndNotifies(t *testing.T) {
	ctx := context.Background()
	a, _ := newTestApp(t, "box")
	fake := newFakeSbx(t)
	host := t.TempDir()
	seedBareSandbox(t, a)
	if _, err := a.CreateProfile(ctx, "Base", "", false, true); err != nil {
		t.Fatalf("create profile: %v", err)
	}
	if _, err := a.AddProfileMount(ctx, "base", host, "/mnt/data", false); err != nil {
		t.Fatalf("add mount: %v", err)
	}
	if err := a.DetachProfileMount(ctx, "box", host, "/mnt/data"); err != nil {
		t.Fatalf("detach mount: %v", err)
	}
	// Re-mount directly to simulate mount still present; removing profile mount clears opt-out.
	events, unsub := a.Hub.Subscribe()
	defer unsub()

	if err := a.RemoveProfileMount(ctx, "base", host, "/mnt/data"); err != nil {
		t.Fatalf("remove profile mount: %v", err)
	}
	cfg, _ := a.Fleet.SandboxByName("box")
	if cfg.App.OptOuts != nil && len(cfg.App.OptOuts.Mounts) != 0 {
		t.Fatalf("opt-out not cleared: %+v", cfg.App.OptOuts.Mounts)
	}
	_ = fake
	waitForTopic(t, events, TopicProfiles)
}

func TestDetachProfileMountKeepsDirectMount(t *testing.T) {
	ctx := context.Background()
	a, _ := newTestApp(t, "box")
	fake := newFakeSbx(t)
	host := t.TempDir()
	seedBareSandbox(t, a)
	if _, err := a.CreateProfile(ctx, "Base", "", false, true); err != nil {
		t.Fatalf("create profile: %v", err)
	}
	if _, err := a.AddProfileMount(ctx, "base", host, "/mnt/shared", false); err != nil {
		t.Fatalf("add profile mount: %v", err)
	}
	if err := a.AddMountAt(ctx, "box", host, "/mnt/shared", false); err != nil {
		t.Fatalf("add direct mount: %v", err)
	}

	if err := a.DetachProfileMount(ctx, "box", host, "/mnt/shared"); err != nil {
		t.Fatalf("detach profile mount: %v", err)
	}
	if !hasMount(fake.mounts(t, "box"), host, "/mnt/shared", false) {
		t.Fatalf("direct mount was unmounted during profile detach: %+v", fake.mounts(t, "box"))
	}
}

func TestProfileMountsForSandboxGroupsNormalizedTarget(t *testing.T) {
	ctx := context.Background()
	a, _ := newTestApp(t, "box")
	newFakeSbx(t)
	host := t.TempDir()
	seedBareSandbox(t, a)
	if _, err := a.CreateProfile(ctx, "P1", "", false, true); err != nil {
		t.Fatalf("create p1: %v", err)
	}
	if _, err := a.CreateProfile(ctx, "P2", "", false, true); err != nil {
		t.Fatalf("create p2: %v", err)
	}
	if _, err := a.AddProfileMount(ctx, "p1", host, "", false); err != nil {
		t.Fatalf("add p1 mount: %v", err)
	}
	if _, err := a.AddProfileMount(ctx, "p2", host, host, true); err != nil {
		t.Fatalf("add p2 mount: %v", err)
	}
	targets, err := a.profileMountsForSandbox(ctx, "box", nil)
	if err != nil {
		t.Fatalf("profileMountsForSandbox: %v", err)
	}
	if len(targets) != 1 || !targets[0].ReadOnly || len(targets[0].ProfileNames) != 2 {
		t.Fatalf("expected merged mount target, got %+v", targets)
	}
}
