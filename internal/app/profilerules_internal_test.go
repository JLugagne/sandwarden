package app

import (
	"context"
	"slices"
	"testing"

	"github.com/JLugagne/sandwarden/internal/fleet"
)

func TestAddRulesToProfileInOnePass(t *testing.T) {
	ctx := context.Background()
	a, _ := seedLockTest(t)

	err := a.AddRulesToProfile(ctx, "web-dev", "allow", []string{"a.example.com", " b.example.com ", "a.example.com", "telemetry.example.com", ""})
	if err != nil {
		t.Fatalf("add rules: %v", err)
	}

	fresh, err := fleet.Open(a.Fleet.Dir())
	if err != nil {
		t.Fatalf("reopen fleet: %v", err)
	}
	p, _ := fresh.Profile("web-dev")
	allow := p.Spec.NetworkAllow()
	for _, host := range []string{"api.github.com", "a.example.com", "b.example.com", "telemetry.example.com"} {
		if !slices.Contains(allow, host) {
			t.Fatalf("allow list %v misses %s", allow, host)
		}
	}
	if len(allow) != 4 {
		t.Fatalf("allow list %v has duplicates", allow)
	}
	if deny := p.Spec.Permissions.Network.Deny; slices.Contains(deny, "telemetry.example.com") {
		t.Fatalf("host still denied after being allowed: %v", deny)
	}
}

func TestAddRulesToProfileRejectsEmptyBatch(t *testing.T) {
	a, _ := seedLockTest(t)
	if err := a.AddRulesToProfile(context.Background(), "web-dev", "allow", []string{" ", ""}); err == nil {
		t.Fatal("expected an error for an empty batch")
	}
}

func TestRemoveRuleFromProfileRejectsInvalidDecision(t *testing.T) {
	a, _ := seedLockTest(t)
	if err := a.RemoveRuleFromProfile(context.Background(), "web-dev", "bogus", "api.github.com"); err == nil {
		t.Fatal("expected an error for unknown decision")
	}
	p, _ := a.Fleet.Profile("web-dev")
	if !slices.Contains(p.Spec.NetworkAllow(), "api.github.com") {
		t.Fatalf("invalid decision modified allow list: %v", p.Spec.NetworkAllow())
	}
}

func TestPruneLedgerKeepsGlobalProfileRulesForUnmanagedSandbox(t *testing.T) {
	ctx := context.Background()
	a, fake := newTestApp(t, "unmanaged")
	newFakeSbx(t)

	if _, err := a.CreateProfile(ctx, "Global", "", false, true); err != nil {
		t.Fatalf("create global profile: %v", err)
	}
	if err := a.Store.RecordAppliedRule(ctx, "global", "unmanaged", "r-1", "example.com", "allow"); err != nil {
		t.Fatalf("record rule: %v", err)
	}

	if err := a.pruneLedger(ctx, map[string]bool{"unmanaged": true}); err != nil {
		t.Fatalf("pruneLedger: %v", err)
	}
	rows, err := a.Store.ListAllAppliedRules(ctx)
	if err != nil {
		t.Fatalf("list rules: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("global rule for unmanaged sandbox was pruned: %+v", rows)
	}
	for _, act := range fake.appliedActions() {
		if act.Action == "remove-id" {
			t.Fatalf("global rule was removed from daemon: %+v", act)
		}
	}
}

func TestDeleteProfileRemovesGlobalRulesAndCachesFromAllSandboxes(t *testing.T) {
	ctx := context.Background()
	a, fake := newTestApp(t, "box", "unmanaged")
	sbxFake := newFakeSbx(t)

	cache, err := a.CreateCache(ctx, CacheInput{Name: "gomod", HostPath: t.TempDir(), TargetPath: "/gomod", Enabled: true})
	if err != nil {
		t.Fatalf("create cache: %v", err)
	}
	if _, err := a.CreateProfile(ctx, "Shared", "", false, true); err != nil {
		t.Fatalf("create profile: %v", err)
	}
	if err := a.AddProfileCache(ctx, "shared", cache.Slug); err != nil {
		t.Fatalf("add profile cache: %v", err)
	}
	seedSandboxConfig(t, a, "box", nil)
	if err := a.Store.RecordAppliedRule(ctx, "shared", "unmanaged", "r-unmanaged", "a.example.com", "allow"); err != nil {
		t.Fatalf("record unmanaged rule: %v", err)
	}
	// Simulate cache mounted in box.
	if _, err := a.ReapplyCaches(ctx, "box"); err != nil {
		t.Fatalf("reapply caches: %v", err)
	}

	if err := a.DeleteProfile(ctx, "shared"); err != nil {
		t.Fatalf("DeleteProfile: %v", err)
	}

	removedUnmanaged := false
	for _, act := range fake.appliedActions() {
		if act.Action == "remove-id" && act.ID == "r-unmanaged" && act.SandboxID == "unmanaged" {
			removedUnmanaged = true
		}
	}
	if !removedUnmanaged {
		t.Fatalf("did not remove daemon rule for unmanaged sandbox: %+v", fake.appliedActions())
	}
	if hasMount(sbxFake.mounts(t, "box"), cache.App.HostPath, cache.App.TargetPath, false) {
		t.Fatalf("cache from deleted global profile remained mounted: %+v", sbxFake.mounts(t, "box"))
	}
}

func TestUpdateProfileToggleGlobalConverges(t *testing.T) {
	ctx := context.Background()
	a, fake := newTestApp(t, "box")
	newFakeSbx(t)

	if _, err := a.CreateProfile(ctx, "Edge", "", false, false); err != nil {
		t.Fatalf("create profile: %v", err)
	}
	if err := a.AddRuleToProfile(ctx, "edge", "allow", "edge.example.com"); err != nil {
		t.Fatalf("add rule: %v", err)
	}

	events, unsub := a.Hub.Subscribe()
	defer unsub()

	if err := a.UpdateProfile(ctx, "edge", "Edge", "", false, true); err != nil {
		t.Fatalf("toggle global on: %v", err)
	}
	waitForTopic(t, events, TopicPolicyRules)
	rows, err := a.Store.ListAppliedRules(ctx, "edge", "box")
	if err != nil || len(rows) != 1 {
		t.Fatalf("expected global rule applied to box, got %+v, err=%v", rows, err)
	}

	if err := a.UpdateProfile(ctx, "edge", "Edge", "", false, false); err != nil {
		t.Fatalf("toggle global off: %v", err)
	}
	rows, err = a.Store.ListAppliedRules(ctx, "edge", "box")
	if err != nil || len(rows) != 0 {
		t.Fatalf("expected rule pruned after disabling global, got %+v, err=%v", rows, err)
	}
	foundRemove := false
	for _, act := range fake.appliedActions() {
		if act.Action == "remove-id" {
			foundRemove = true
		}
	}
	if !foundRemove {
		t.Fatal("expected daemon rule removal after disabling global")
	}
}

func TestReconcileContinuesPastLockedSandboxAndPrunesLedger(t *testing.T) {
	ctx := context.Background()
	a, _ := newTestApp(t, "box-a")
	newFakeSbx(t)
	if err := a.Store.RecordAppliedRule(ctx, "gone-profile", "ghost", "r-stale", "old.example.com", "allow"); err != nil {
		t.Fatalf("seed stale rule: %v", err)
	}
	if err := a.reconcile(ctx, false); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	rows, err := a.Store.ListAllAppliedRules(ctx)
	if err != nil || len(rows) != 0 {
		t.Fatalf("stale ledger row not pruned: %+v, err=%v", rows, err)
	}
}
