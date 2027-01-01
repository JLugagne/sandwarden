package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/JLugagne/sandwarden/internal/fleet"
	"github.com/JLugagne/sandwarden/internal/sbx"
	"github.com/JLugagne/sandwarden/internal/store"
)

func newCustomTestApp(t *testing.T, handler http.Handler) *App {
	t.Helper()
	socket := filepath.Join(shortTempDir(t), "sandboxd.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	server := &http.Server{Handler: handler}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })

	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })

	fl, err := fleet.Open(filepath.Join(t.TempDir(), "config"))
	if err != nil {
		t.Fatalf("open fleet: %v", err)
	}
	return New(sbx.New(socket), st, fl)
}

func TestRecreateSandboxValidatesArgsBeforeDelete(t *testing.T) {
	ctx := context.Background()
	a, fake := newTestApp(t, "box")
	newFakeSbx(t)

	spec := fleet.NewMixin("")
	spec.DisplayName = "box"
	spec.Requires = &fleet.SpecRequires{Agent: "claude"}
	if _, err := a.Fleet.CreateSandbox("box", spec, fleet.SandboxApp{
		Sandbox: "box",
		Create:  &fleet.SandboxCreate{Skills: "bogus"},
	}); err != nil {
		t.Fatalf("create sandbox: %v", err)
	}

	err := a.RecreateSandbox(ctx, "box", io.Discard)
	if err == nil {
		t.Fatal("expected invalid CreateOptions to fail before deleting")
	}
	if !fake.hasSandbox("box") {
		t.Fatal("live sandbox was deleted despite invalid CreateOptions")
	}
}

func TestRecreateSandboxBoundsDeleteTimeout(t *testing.T) {
	ctx := context.Background()
	a, fake := newTestApp(t, "box")
	newFakeSbx(t)

	spec := fleet.NewMixin("")
	spec.DisplayName = "box"
	spec.Requires = &fleet.SpecRequires{Agent: "claude"}
	if _, err := a.Fleet.CreateSandbox("box", spec, fleet.SandboxApp{Sandbox: "box"}); err != nil {
		t.Fatalf("create sandbox: %v", err)
	}

	fake.setDeleteDelay(2 * time.Second)
	restore := deleteSandboxTimeout
	deleteSandboxTimeout = 150 * time.Millisecond
	defer func() { deleteSandboxTimeout = restore }()

	start := time.Now()
	err := a.RecreateSandbox(ctx, "box", io.Discard)
	if err == nil {
		t.Fatal("expected bounded delete timeout error")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("RecreateSandbox blocked for %s", elapsed)
	}
	if !strings.Contains(err.Error(), "did not answer") {
		t.Fatalf("error = %v, want timeout explanation", err)
	}
}

func TestRecreateSandboxClearsAppliedLedgerAfterDelete(t *testing.T) {
	ctx := context.Background()
	a, _ := newTestApp(t, "box")
	newFakeSbx(t)

	spec := fleet.NewMixin("")
	spec.DisplayName = "box"
	spec.Requires = &fleet.SpecRequires{Agent: "claude"}
	if _, err := a.Fleet.CreateSandbox("box", spec, fleet.SandboxApp{Sandbox: "box"}); err != nil {
		t.Fatalf("create sandbox: %v", err)
	}
	if err := a.Store.RecordAppliedRule(ctx, "web-dev", "box", "stale-r1", "api.example.com", "allow"); err != nil {
		t.Fatalf("record stale rule: %v", err)
	}

	if err := a.RecreateSandbox(ctx, "box", io.Discard); err != nil {
		t.Fatalf("RecreateSandbox: %v", err)
	}
	rows, err := a.Store.ListAppliedRules(ctx, "web-dev", "box")
	if err != nil {
		t.Fatalf("ListAppliedRules: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("stale ledger rows survived recreate: %+v", rows)
	}
}

func TestCreateSandboxFailsHardOnNetworkPolicyErrorAndStillApplies(t *testing.T) {
	ctx := context.Background()
	a, fake := newTestApp(t)
	newFakeSbx(t)

	profile := fleet.NewMixin("")
	profile.DisplayName = "Default"
	if _, err := a.Fleet.CreateProfile("Default", profile, fleet.ProfileApp{Default: true}); err != nil {
		t.Fatalf("create profile: %v", err)
	}

	// Install a fake sbx script that records whether a post-create mount/inspect ran.
	logPath := newSkillsStub(t)
	fake.mu.Lock()
	fake.policyErr = "policy rejected"
	fake.mu.Unlock()

	cacheDir := t.TempDir()
	if _, err := a.CreateCache(ctx, CacheInput{
		Name:       "go-build",
		HostPath:   cacheDir,
		TargetPath: "/cache/go-build",
		AutoAttach: true,
		Enabled:    true,
	}); err != nil {
		t.Fatalf("create cache: %v", err)
	}

	req := CreateRequest{
		Opts: sbx.CreateOptions{
			Agent:         "claude",
			Name:          "box",
			NetworkPolicy: sbx.NetworkPolicyClosed,
		},
		AttachCaches: true,
	}
	var out bytes.Buffer
	err := a.CreateSandbox(ctx, req, &out)
	if err == nil {
		t.Fatalf("expected CreateSandbox to fail hard on network policy error; output:\n%s", out.String())
	}
	if !strings.Contains(err.Error(), "policy rejected") {
		t.Fatalf("error = %v, want policy rejected", err)
	}
	if _, ok := a.Fleet.SandboxByName("box"); !ok {
		t.Fatal("sandbox config should still be recorded")
	}
	if countCalls(skillCalls(t, logPath), "mount") == 0 {
		t.Fatalf("expected Apply to still run after network policy failure; calls=%v", skillCalls(t, logPath))
	}
}

func TestCreateSandboxClearsStaleLedgerBeforeApply(t *testing.T) {
	ctx := context.Background()
	a, fake := newTestApp(t)
	newFakeSbx(t)

	profile := fleet.NewMixin("")
	profile.DisplayName = "Web"
	profile.Permissions = &fleet.SpecPermission{Network: &fleet.SpecNetwork{Allow: []string{"api.example.com"}}}
	if _, err := a.Fleet.CreateProfile("Web", profile, fleet.ProfileApp{}); err != nil {
		t.Fatalf("create profile: %v", err)
	}
	if err := a.Store.RecordAppliedRule(ctx, "web", "box", "stale-id", "api.example.com", "allow"); err != nil {
		t.Fatalf("seed stale rule: %v", err)
	}

	req := CreateRequest{
		Opts:     sbx.CreateOptions{Agent: "claude", Name: "box"},
		Profiles: []string{"web"},
	}
	if err := a.CreateSandbox(ctx, req, io.Discard); err != nil {
		t.Fatalf("CreateSandbox: %v", err)
	}
	rows, err := a.Store.ListAppliedRules(ctx, "web", "box")
	if err != nil {
		t.Fatalf("ListAppliedRules: %v", err)
	}
	if len(rows) != 1 || rows[0].RuleID == "stale-id" {
		t.Fatalf("expected stale rule to be replaced with freshly applied rule, got %+v", rows)
	}
	if len(fake.appliedActions()) == 0 {
		t.Fatal("expected Apply to install the rule on the daemon")
	}
}

func TestCreateSandboxFailsWhenListSandboxesFailsForUnnamed(t *testing.T) {
	ctx := context.Background()
	logPath := newSkillsStub(t)
	a := newCustomTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/sandbox" {
			http.Error(w, "daemon unavailable", http.StatusInternalServerError)
			return
		}
		http.NotFound(w, r)
	}))

	_, err := a.sandboxNameSet(ctx)
	if err == nil {
		t.Fatal("expected sandboxNameSet to return error on list failure")
	}

	req := CreateRequest{Opts: sbx.CreateOptions{Agent: "claude"}}
	err = a.CreateSandbox(ctx, req, io.Discard)
	if err == nil {
		t.Fatal("expected unnamed CreateSandbox to fail when ListSandboxes fails")
	}
	if countCalls(skillCalls(t, logPath), "create") != 0 {
		t.Fatalf("CreateSandbox must abort before invoking sbx create; calls=%v", skillCalls(t, logPath))
	}
}

func TestDeleteSandboxFailurePreservesRulesAndLedger(t *testing.T) {
	ctx := context.Background()
	var policyCalls atomic.Int32
	a := newCustomTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodDelete && r.URL.Path == "/sandbox/box":
			http.Error(w, "sandbox has active session", http.StatusConflict)
		case r.Method == http.MethodPost && r.URL.Path == "/policy/network/rules":
			policyCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"results": []any{}})
		default:
			http.NotFound(w, r)
		}
	}))

	if _, err := a.Fleet.CreateSandbox("box", fleet.NewMixin(""), fleet.SandboxApp{Sandbox: "box", Profiles: []string{"web-dev"}}); err != nil {
		t.Fatalf("create sandbox: %v", err)
	}
	if err := a.Store.RecordAppliedRule(ctx, "web-dev", "box", "r1", "api.example.com", "allow"); err != nil {
		t.Fatalf("record rule: %v", err)
	}

	err := a.DeleteSandbox(ctx, "box", false, true)
	if err == nil {
		t.Fatal("expected delete failure")
	}
	if policyCalls.Load() != 0 {
		t.Fatalf("failed delete must not strip rules from a live sandbox, got %d policy calls", policyCalls.Load())
	}
	rows, err := a.Store.ListAppliedRules(ctx, "web-dev", "box")
	if err != nil || len(rows) != 1 {
		t.Fatalf("ledger must stay intact after failed delete: %+v, %v", rows, err)
	}
	if _, ok := a.Fleet.SandboxByName("box"); !ok {
		t.Fatal("config must stay intact after failed delete")
	}
}

func TestDeleteSandboxRemovesOrphanedAndGlobalLedgerRules(t *testing.T) {
	ctx := context.Background()
	a, fake := newTestApp(t, "unconfigured")

	fake.mu.Lock()
	fake.scopes["r-global"] = "unconfigured"
	fake.mu.Unlock()
	if err := a.Store.RecordAppliedRule(ctx, "global-prof", "unconfigured", "r-global", "shared.example.com", "allow"); err != nil {
		t.Fatalf("record rule: %v", err)
	}

	if err := a.DeleteSandbox(ctx, "unconfigured", true, false); err != nil {
		t.Fatalf("DeleteSandbox: %v", err)
	}
	if fake.ruleExists("r-global") {
		t.Fatal("expected daemon rule for deleted unconfigured sandbox to be removed")
	}
	rows, err := a.Store.ListAppliedRules(ctx, "global-prof", "unconfigured")
	if err != nil || len(rows) != 0 {
		t.Fatalf("ledger rows not cleared: %+v, %v", rows, err)
	}
}

func TestSetSandboxRunArgsAndMigrateSandboxLockFleet(t *testing.T) {
	ctx := context.Background()
	a, _ := newTestApp(t, "box")
	newFakeSbx(t)

	// Create a legacy spec.yaml sandbox directory directly on disk.
	legacyDir := filepath.Join(a.Fleet.Dir(), "sandboxes", "legacy-box")
	if err := os.MkdirAll(legacyDir, 0o755); err != nil {
		t.Fatalf("mkdir legacy: %v", err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "spec.yaml"), []byte("displayName: legacy-box\nrequires:\n  agent: claude\n"), 0o644); err != nil {
		t.Fatalf("write legacy spec: %v", err)
	}
	if err := a.Fleet.Reload(); err != nil {
		t.Fatalf("reload: %v", err)
	}

	holder, err := fleet.AcquireLock(a.Fleet.Dir(), 0)
	if err != nil {
		t.Fatalf("acquire lock: %v", err)
	}
	restore := lockWait
	lockWait = 50 * time.Millisecond
	defer func() { lockWait = restore }()

	if err := a.SetSandboxRunArgs(ctx, "box", "--model sonnet"); !errors.Is(err, fleet.ErrLocked) {
		t.Fatalf("SetSandboxRunArgs err = %v, want fleet.ErrLocked", err)
	}
	if _, err := a.MigrateSandbox("legacy-box"); !errors.Is(err, fleet.ErrLocked) {
		t.Fatalf("MigrateSandbox err = %v, want fleet.ErrLocked", err)
	}
	_ = holder.Release()

	changed, err := a.MigrateSandbox("legacy-box")
	if err != nil {
		t.Fatalf("MigrateSandbox after unlock: %v", err)
	}
	if !changed {
		t.Fatal("expected MigrateSandbox to convert legacy spec.yaml")
	}
	if err := a.SetSandboxRunArgs(ctx, "box", "--model sonnet"); err != nil {
		t.Fatalf("SetSandboxRunArgs after unlock: %v", err)
	}
}

func TestAddAndRemoveMountAtNormalizeAndNotifyOnLiveFailure(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	ctx := context.Background()
	a, _ := newTestApp(t, "box")

	// Failing sbx binary for mount/umount so we verify Notify still fires after SaveSandbox.
	bin := filepath.Join(t.TempDir(), "sbx")
	script := "#!/bin/sh\nif [ \"$1\" = mount ] || [ \"$1\" = umount ]; then exit 1; fi\nexit 0\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("write failing sbx: %v", err)
	}
	t.Setenv("SBX_BINARY", bin)

	events, unsub := a.Hub.Subscribe()
	defer unsub()

	src := filepath.Join(home, "src")
	if err := a.AddMountAt(ctx, "box", "~/src", "", false); err == nil {
		t.Fatal("expected live mount error to propagate")
	}
	waitForTopic(t, events, TopicSandbox("box"))

	// Adding with explicit target equal to host path replaces the implicit-target entry.
	if err := a.AddMountAt(ctx, "box", src, " "+src+" ", true); err == nil {
		t.Fatal("expected live mount error to propagate")
	}
	cfg, ok := a.Fleet.SandboxByName("box")
	if !ok || len(cfg.App.Mounts) != 1 || !cfg.App.Mounts[0].ReadOnly {
		t.Fatalf("expected single replaced read-only mount, got %+v", cfg.App.Mounts)
	}

	// Removing with ~/src and padded explicit target removes the saved entry and notifies despite unmount error.
	if err := a.RemoveMountAt(ctx, "box", "~/src", " "+src+" "); err == nil {
		t.Fatal("expected live unmount error to propagate")
	}
	waitForTopic(t, events, TopicSandbox("box"))

	cfg, ok = a.Fleet.SandboxByName("box")
	if !ok || len(cfg.App.Mounts) != 0 {
		t.Fatalf("expected mount to be removed, got %+v", cfg.App.Mounts)
	}
}

func TestStatsTrackerCounterResetDoesNotWrapTo100(t *testing.T) {
	tracker := newStatsTracker()
	tracker.record("box", sbx.StatsSample{CPUBusy: 500, CPUTotal: 1000, MemoryTotalKB: 1024, MemoryAvailKB: 512}, time.Now())

	// Both counters drop (e.g., VM reboot).
	afterReset := tracker.record("box", sbx.StatsSample{CPUBusy: 10, CPUTotal: 20, MemoryTotalKB: 1024, MemoryAvailKB: 512}, time.Now())
	if afterReset.CPUPercent != 0 {
		t.Fatalf("counter reset wrapped CPU to %v%%, want 0", afterReset.CPUPercent)
	}

	// Only busy drops while total advances.
	tracker.record("box", sbx.StatsSample{CPUBusy: 500, CPUTotal: 1000}, time.Now())
	busyDrop := tracker.record("box", sbx.StatsSample{CPUBusy: 400, CPUTotal: 1200}, time.Now())
	if busyDrop.CPUPercent != 0 {
		t.Fatalf("busy counter drop wrapped CPU to %v%%, want 0", busyDrop.CPUPercent)
	}
}

func TestSampleStatsCancelledCtxDoesNotRecordProbeFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	a, _ := newTestApp(t, "box")
	newFakeSbx(t)

	cancel()
	// Also test with a live list response when ctx cancels before probe failure handling.
	a.sampleStats(ctx)
	if !a.stats.probes.ready("box", time.Now()) {
		t.Fatal("cancelled context must not back off probe")
	}

	// Direct check when ListSandboxes succeeds on a fresh context, but ctx is already cancelled before fail().
	liveCtx := context.Background()
	cancelAfterList := t.TempDir()
	script := filepath.Join(cancelAfterList, "sbx")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nsleep 0.2\nexit 1\n"), 0o755); err != nil {
		t.Fatalf("write sbx: %v", err)
	}
	t.Setenv("SBX_BINARY", script)

	pctx, pcancel := context.WithCancel(liveCtx)
	go func() {
		time.Sleep(50 * time.Millisecond)
		pcancel()
	}()
	a.sampleStats(pctx)
	if !a.stats.probes.ready("box", time.Now()) {
		t.Fatal("probe cancelled by parent ctx must not record a backoff failure")
	}
}

func TestStoppingRefcountAndApplyCancel(t *testing.T) {
	a, fake := newTestApp(t, "box")
	newFakeSbx(t)

	a.markStopping("box")
	a.markStopping("box")
	a.clearStopping("box")
	if !a.isStopping("box") {
		t.Fatal("expected box to remain stopping while one stop is still in flight")
	}
	a.clearStopping("box")
	if a.isStopping("box") {
		t.Fatal("expected box to clear stopping once all stops finish")
	}

	// Cancelling applyWhenReady when StopSandbox starts.
	applyCtx, done := a.startApplyContext("box", context.Background())
	defer done()
	fake.mu.Lock()
	fake.stopDelay = 100 * time.Millisecond
	fake.stopEntered = make(chan string, 1)
	fake.mu.Unlock()

	errCh := make(chan error, 1)
	go func() { errCh <- a.StopSandbox(context.Background(), "box") }()
	<-fake.stopEntered

	select {
	case <-applyCtx.Done():
	case <-time.After(time.Second):
		t.Fatal("StopSandbox did not cancel in-flight applyWhenReady context")
	}
	if err := <-errCh; err != nil {
		t.Fatalf("StopSandbox: %v", err)
	}
}

func TestJobBrokerUniqueIDsCancelOnReplaceAndDone(t *testing.T) {
	hub := NewHub()
	b := NewJobBroker(hub)

	const n = 50
	ids := make([]string, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			ids[i] = b.Start(context.Background(), "", func(ctx context.Context, w io.Writer) error {
				return nil
			})
		}()
	}
	close(start)
	wg.Wait()

	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			t.Fatalf("duplicate generated job id %q", id)
		}
		seen[id] = true
	}

	// Replacing a running job with the same ID cancels the first job.
	firstCancelled := make(chan struct{})
	b.Start(context.Background(), "shared", func(ctx context.Context, w io.Writer) error {
		<-ctx.Done()
		close(firstCancelled)
		return ctx.Err()
	})
	b.Start(context.Background(), "shared", func(ctx context.Context, w io.Writer) error {
		return nil
	})
	select {
	case <-firstCancelled:
	case <-time.After(time.Second):
		t.Fatal("replacing a running job with the same ID did not cancel the previous job")
	}

	// Finishing a job cancels its context.
	ctxCh := make(chan context.Context, 1)
	b.Start(context.Background(), "leak-check", func(ctx context.Context, w io.Writer) error {
		ctxCh <- ctx
		return nil
	})
	jctx := <-ctxCh
	select {
	case <-jctx.Done():
	case <-time.After(time.Second):
		t.Fatal("finished job did not cancel its child context")
	}
}

func TestTrafficSignatureSeparatesBlockedAndAllowed(t *testing.T) {
	entry := sbx.LogEntry{VMName: "box", Host: "a.test", Rule: "r1", ProxyType: "https", LastSeen: "t1", CountSince: 1}
	blocked := sbx.PolicyLog{BlockedHosts: []sbx.LogEntry{entry}}
	allowed := sbx.PolicyLog{AllowedHosts: []sbx.LogEntry{entry}}
	if trafficSignature(blocked) == trafficSignature(allowed) {
		t.Fatal("trafficSignature collided between BlockedHosts and AllowedHosts")
	}
}

func TestCheckBlockedSerializesConcurrentCalls(t *testing.T) {
	ctx := context.Background()
	var inFlight atomic.Int32
	var maxInFlight atomic.Int32
	a := newCustomTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/policy/network/log":
			cur := inFlight.Add(1)
			for {
				prev := maxInFlight.Load()
				if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
					break
				}
			}
			time.Sleep(30 * time.Millisecond)
			inFlight.Add(-1)
			_ = json.NewEncoder(w).Encode(sbx.PolicyLog{
				BlockedHosts: []sbx.LogEntry{{Host: "a.test", VMName: "box", CountSince: 1}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/policy/network/rules":
			_ = json.NewEncoder(w).Encode(map[string]any{"rules": []any{}})
		default:
			http.NotFound(w, r)
		}
	}))

	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			a.checkBlocked(ctx, false)
		}()
	}
	wg.Wait()

	if maxInFlight.Load() > 1 {
		t.Fatalf("checkBlocked overlapped daemon fetches (max concurrent = %d)", maxInFlight.Load())
	}
}

func TestNotifierStopAndPerTopicSerialization(t *testing.T) {
	var flushed atomic.Int32
	stopN := newNotifier(func(Topic) { flushed.Add(1) })
	stopN.notify(TopicSandboxes)
	stopN.Stop()
	time.Sleep(300 * time.Millisecond)
	if flushed.Load() != 0 {
		t.Fatalf("stopped notifier still flushed %d time(s)", flushed.Load())
	}

	var inFlight atomic.Int32
	var maxInFlight atomic.Int32
	var mu sync.Mutex
	var order []string
	serialN := newNotifier(func(topic Topic) {
		cur := inFlight.Add(1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		time.Sleep(80 * time.Millisecond)
		mu.Lock()
		order = append(order, string(topic))
		mu.Unlock()
		inFlight.Add(-1)
	})
	defer serialN.Stop()

	// Trigger two overlapping drains for the same topic.
	go serialN.drain()
	serialN.notify(TopicSandboxes)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		serialN.drain()
	}()
	go func() {
		defer wg.Done()
		time.Sleep(10 * time.Millisecond)
		serialN.notify(TopicSandboxes)
		serialN.drain()
	}()
	wg.Wait()

	if maxInFlight.Load() > 1 {
		t.Fatalf("notifier overlapped flushes for same topic (max concurrent = %d)", maxInFlight.Load())
	}
}

func TestCreateDriftHandlesWorkspaceTargetSuffix(t *testing.T) {
	ctx := context.Background()
	a := newCustomTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/sandbox/box" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":        "box",
				"name":      "box",
				"status":    "running",
				"workspace": "/host/repo",
				"additional_workspaces": []map[string]string{
					{"dir": "/host/docs"},
					{"dir": "/host/plain"},
				},
			})
			return
		}
		http.NotFound(w, r)
	}))
	newFakeSbx(t)

	s := &fleet.Sandbox{
		Spec: fleet.NewMixin(""),
		App: fleet.SandboxApp{
			Sandbox: "box",
			Create: &fleet.SandboxCreate{
				Workspaces: []string{
					"/host/repo:/workspace",
					"/host/docs:/docs:ro",
					"/host/plain:ro",
				},
			},
		},
	}
	s.Spec.DisplayName = "box"
	drift := a.createDrift(ctx, s)
	if len(drift) != 0 {
		t.Fatalf("unexpected drift warnings for target-mapped workspaces: %v", drift)
	}

	// Ensure a truly missing workspace still reports drift.
	s.App.Create.Workspaces = append(s.App.Create.Workspaces, "/host/missing:/missing")
	drift = a.createDrift(ctx, s)
	if len(drift) != 1 || !strings.Contains(drift[0], "/host/missing:/missing") {
		t.Fatalf("expected drift for missing workspace, got %v", drift)
	}
}

func TestCreateSandboxCollectsApplyError(t *testing.T) {
	ctx := context.Background()
	// Daemon returns stopped status for box so Apply fails with "not running".
	a, fake := newTestApp(t)
	newFakeSbx(t)
	fake.mu.Lock()
	fake.statuses["box"] = "stopped"
	fake.mu.Unlock()

	req := CreateRequest{
		Opts: sbx.CreateOptions{Agent: "claude", Name: "box"},
	}
	err := a.CreateSandbox(ctx, req, io.Discard)
	if err == nil {
		t.Fatal("expected CreateSandbox to return Apply error when sandbox is not running")
	}
	if !strings.Contains(err.Error(), "not running") {
		t.Fatalf("error = %v, want not running", err)
	}
}
