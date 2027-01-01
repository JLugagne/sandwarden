package app

import (
	"context"
	"testing"
	"time"

	"github.com/JLugagne/sandwarden/internal/fleet"
	"github.com/JLugagne/sandwarden/internal/sbx"
)

func drainBlocked(ch <-chan Event) []BlockedEvent {
	var out []BlockedEvent
	for {
		select {
		case ev := <-ch:
			if ev.Topic == TopicBlocked {
				if data, ok := ev.Data.(BlockedEvent); ok {
					out = append(out, data)
				}
			}
		default:
			return out
		}
	}
}

func TestCheckBlockedSeedsBeforeNotifyingEvenWithoutSeedFlag(t *testing.T) {
	ctx := context.Background()
	a, fake := newTestApp(t, "box")
	events, unsub := a.Hub.Subscribe()
	defer unsub()

	fake.mu.Lock()
	fake.policyLog = sbx.PolicyLog{
		BlockedHosts: []sbx.LogEntry{
			{Host: "old.test", VMName: "box", ProxyType: "https", Rule: "default-deny", CountSince: 1},
		},
	}
	fake.mu.Unlock()

	// Simulates watchEvents receiving a policy.* event before pollBlocked runs its initial seed.
	a.checkBlocked(ctx, false)
	if got := drainBlocked(events); len(got) != 0 {
		t.Fatalf("expected initial checkBlocked to seed without notifying, got %+v", got)
	}

	fake.mu.Lock()
	fake.policyLog.BlockedHosts = append(fake.policyLog.BlockedHosts,
		sbx.LogEntry{Host: "new.test", VMName: "box", ProxyType: "https", Rule: "default-deny", CountSince: 1},
	)
	fake.mu.Unlock()

	a.checkBlocked(ctx, false)
	got := drainBlocked(events)
	if len(got) != 1 || got[0].Host != "new.test" {
		t.Fatalf("expected notification for new.test only, got %+v", got)
	}
}

func TestCheckBlockedRespectsExplicitRulesButNotCatchAll(t *testing.T) {
	ctx := context.Background()
	a, fake := newTestApp(t, "box")
	events, unsub := a.Hub.Subscribe()
	defer unsub()

	// Initial empty seed.
	a.checkBlocked(ctx, true)

	fake.mu.Lock()
	fake.policyRules = []sbx.PolicyRule{
		{ID: "catch-all", Scope: "local", SandboxID: "box", Decision: "deny", Resources: []string{"**"}},
		{ID: "explicit-deny", Scope: "local", SandboxID: "box", Decision: "deny", Resources: []string{"denied.test"}},
		{ID: "explicit-allow", Scope: "local", SandboxID: "box", Decision: "allow", Resources: []string{"allowed.test"}},
		{ID: "http-deny", Scope: "local", SandboxID: "box", ResourceType: "http", Decision: "http-deny", Resources: []string{"https://http.test/admin"}},
		{ID: "other-box", Scope: "local", AppliesTo: "box-2", Decision: "deny", Resources: []string{"applies.test"}},
	}
	fake.policyLog = sbx.PolicyLog{
		BlockedHosts: []sbx.LogEntry{
			{Host: "pending.test", VMName: "box", ProxyType: "https", Rule: "default-deny", CountSince: 1},
			{Host: "denied.test", VMName: "box", ProxyType: "https", Rule: "explicit-deny", CountSince: 1},
			{Host: "allowed.test", VMName: "box", ProxyType: "https", Rule: "default-deny", CountSince: 1},
			{Host: "http.test", VMName: "box", ProxyType: "https", Rule: "default-deny", CountSince: 1},
			{Host: "applies.test", VMName: "box", ProxyType: "https", Rule: "default-deny", CountSince: 1},
		},
	}
	fake.mu.Unlock()

	a.checkBlocked(ctx, false)
	got := drainBlocked(events)
	hosts := map[string]bool{}
	for _, ev := range got {
		hosts[ev.Host] = true
	}
	for _, want := range []string{"pending.test", "http.test", "applies.test"} {
		if !hosts[want] {
			t.Errorf("expected notification for %q, got %+v", want, got)
		}
	}
	for _, unwanted := range []string{"denied.test", "allowed.test"} {
		if hosts[unwanted] {
			t.Errorf("did not expect notification for %q, got %+v", unwanted, got)
		}
	}
}

func TestCheckBlockedPrunesClearedEntriesSoReblockNotifies(t *testing.T) {
	ctx := context.Background()
	a, fake := newTestApp(t, "box")
	events, unsub := a.Hub.Subscribe()
	defer unsub()

	a.checkBlocked(ctx, true)

	fake.mu.Lock()
	fake.policyLog = sbx.PolicyLog{
		BlockedHosts: []sbx.LogEntry{{Host: "flaky.test", VMName: "box", CountSince: 1}},
	}
	fake.mu.Unlock()
	a.checkBlocked(ctx, false)
	if got := drainBlocked(events); len(got) != 1 {
		t.Fatalf("first block: got %d events, want 1", len(got))
	}

	fake.mu.Lock()
	fake.policyLog = sbx.PolicyLog{}
	fake.mu.Unlock()
	a.checkBlocked(ctx, false)

	fake.mu.Lock()
	fake.policyLog = sbx.PolicyLog{
		BlockedHosts: []sbx.LogEntry{{Host: "flaky.test", VMName: "box", CountSince: 1}},
	}
	fake.mu.Unlock()
	a.checkBlocked(ctx, false)
	if got := drainBlocked(events); len(got) != 1 {
		t.Fatalf("re-block after clear: got %d events, want 1", len(got))
	}
}

func TestTrafficSignatureIncludesRuleAndProxyType(t *testing.T) {
	base := sbx.PolicyLog{BlockedHosts: []sbx.LogEntry{{VMName: "box", Host: "a.test", Rule: "default-deny", ProxyType: "http", LastSeen: "t1", CountSince: 1}}}
	changedRule := sbx.PolicyLog{BlockedHosts: []sbx.LogEntry{{VMName: "box", Host: "a.test", Rule: "r2", ProxyType: "http", LastSeen: "t1", CountSince: 1}}}
	changedProxy := sbx.PolicyLog{BlockedHosts: []sbx.LogEntry{{VMName: "box", Host: "a.test", Rule: "default-deny", ProxyType: "https", LastSeen: "t1", CountSince: 1}}}

	if trafficSignature(base) == trafficSignature(changedRule) {
		t.Fatal("trafficSignature ignored Rule change")
	}
	if trafficSignature(base) == trafficSignature(changedProxy) {
		t.Fatal("trafficSignature ignored ProxyType change")
	}
}

func TestAddRulesToProfileSurfacesDaemonError(t *testing.T) {
	ctx := context.Background()
	a, fake := seedLockTest(t)
	events, unsub := a.Hub.Subscribe()
	defer unsub()

	fake.mu.Lock()
	fake.policyErr = "daemon rejected rule"
	fake.mu.Unlock()

	err := a.AddRulesToProfile(ctx, "web-dev", "allow", []string{"new.example.com"})
	if err == nil {
		t.Fatal("expected daemon error to be returned instead of swallowed")
	}
	select {
	case <-events:
	case <-time.After(1 * time.Second):
		t.Fatal("expected topic notifications after profile update")
	}
}

func TestRemoveRuleFromProfileSurfacesDaemonError(t *testing.T) {
	ctx := context.Background()
	a, fake := seedLockTest(t)
	events, unsub := a.Hub.Subscribe()
	defer unsub()

	if err := a.AddRuleToProfile(ctx, "web-dev", "allow", "extra.example.com"); err != nil {
		t.Fatalf("seed rule: %v", err)
	}
	fake.mu.Lock()
	fake.policyErr = "remove rejected"
	fake.mu.Unlock()

	if err := a.RemoveRuleFromProfile(ctx, "web-dev", "allow", "extra.example.com"); err == nil {
		t.Fatal("expected RemoveRuleFromProfile to return daemon error")
	}
	select {
	case <-events:
	case <-time.After(1 * time.Second):
		t.Fatal("expected topic notifications after profile rule removal")
	}
}

func TestConvergeProfileRulesGlobalCollectsErrorsAcrossSandboxes(t *testing.T) {
	ctx := context.Background()
	a, fake := newTestApp(t, "alpha", "beta")
	events, unsub := a.Hub.Subscribe()
	defer unsub()

	profile := fleet.NewMixin("")
	profile.DisplayName = "Shared"
	profile.Permissions = &fleet.SpecPermission{Network: &fleet.SpecNetwork{Allow: []string{"api.shared.test"}}}
	created, err := a.Fleet.CreateProfile("Shared", profile, fleet.ProfileApp{Global: true})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}

	fake.mu.Lock()
	fake.policyErr = "policy locked"
	fake.mu.Unlock()

	err = a.convergeProfileRules(ctx, created)
	if err == nil {
		t.Fatal("expected error when daemon rejects global profile rules")
	}
	if got := len(fake.appliedActions()); got != 2 {
		t.Fatalf("expected convergence to attempt both sandboxes, got %d actions", got)
	}
	select {
	case <-events:
	case <-time.After(1 * time.Second):
		t.Fatal("expected topic notifications after global convergence")
	}
}

func TestCheckBlockedDoesNotSeedOnPolicyLogError(t *testing.T) {
	ctx := context.Background()
	a, fake := newTestApp(t, "box")
	events, unsub := a.Hub.Subscribe()
	defer unsub()

	fake.mu.Lock()
	fake.policyLogErr = true
	fake.mu.Unlock()
	a.checkBlocked(ctx, false)

	fake.mu.Lock()
	fake.policyLogErr = false
	fake.policyLog = sbx.PolicyLog{
		BlockedHosts: []sbx.LogEntry{{Host: "existing.test", VMName: "box", CountSince: 1}},
	}
	fake.mu.Unlock()

	a.checkBlocked(ctx, false)
	if got := drainBlocked(events); len(got) != 0 {
		t.Fatalf("first successful snapshot should seed without notifying, got %+v", got)
	}

	fake.mu.Lock()
	fake.policyLog.BlockedHosts = append(fake.policyLog.BlockedHosts,
		sbx.LogEntry{Host: "fresh.test", VMName: "box", CountSince: 1},
	)
	fake.mu.Unlock()

	a.checkBlocked(ctx, false)
	got := drainBlocked(events)
	if len(got) != 1 || got[0].Host != "fresh.test" {
		t.Fatalf("expected fresh.test notification after seed, got %+v", got)
	}
}

func TestCheckBlockedFailsOpenWhenListPolicyRulesFails(t *testing.T) {
	ctx := context.Background()
	a, fake := newTestApp(t, "box")
	events, unsub := a.Hub.Subscribe()
	defer unsub()

	a.checkBlocked(ctx, true)

	fake.mu.Lock()
	fake.policyRulesErr = true
	fake.policyLog = sbx.PolicyLog{
		BlockedHosts: []sbx.LogEntry{{Host: "mystery.test", VMName: "box", CountSince: 1}},
	}
	fake.mu.Unlock()

	a.checkBlocked(ctx, false)
	got := drainBlocked(events)
	if len(got) != 1 || got[0].Host != "mystery.test" {
		t.Fatalf("expected fail-open notification for mystery.test, got %+v", got)
	}
}

func TestPolicyDecisionForEntryEdgeCases(t *testing.T) {
	rules := []sbx.PolicyRule{
		{ID: "disabled", Scope: "global", Decision: "deny", Resources: []string{"disabled.test"}, Status: "disabled"},
		{ID: "inactive", Scope: "global", Decision: "allow", Resources: []string{"inactive.test"}, Status: "inactive"},
		{ID: "http-under", Scope: "global", Decision: "http_allow", Resources: []string{"http.test"}},
		{ID: "path-deny", Scope: "global", Decision: "deny", Resources: []string{"https://docs.test/private"}},
		{ID: "wild-deny", Scope: "global", Decision: "deny", Resources: []string{"*.blocked.test"}},
		{ID: "exact-allow", Scope: "global", Decision: "allow", Resources: []string{"sub.blocked.test"}},
		{ID: "case-allow", Scope: "local", SandboxID: "My Box", Decision: "allow", Resources: []string{"API.EXAMPLE.TEST:443"}},
	}

	cases := []struct {
		name  string
		entry sbx.LogEntry
		want  string
	}{
		{name: "disabled rule ignored", entry: sbx.LogEntry{Host: "disabled.test", VMName: "box"}, want: ""},
		{name: "inactive rule ignored", entry: sbx.LogEntry{Host: "inactive.test", VMName: "box"}, want: ""},
		{name: "http_allow prefix ignored", entry: sbx.LogEntry{Host: "http.test", VMName: "box"}, want: ""},
		{name: "url path rule ignored", entry: sbx.LogEntry{Host: "docs.test", VMName: "box"}, want: ""},
		{name: "wildcard deny beats exact allow", entry: sbx.LogEntry{Host: "sub.blocked.test", VMName: "box"}, want: "deny"},
		{name: "case port and slug normalized", entry: sbx.LogEntry{Host: "api.example.test:8443", VMName: "my-box"}, want: "allow"},
		{name: "non-matching sandbox stays pending", entry: sbx.LogEntry{Host: "api.example.test", VMName: "other-box"}, want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := policyDecisionForEntry(rules, tc.entry); got != tc.want {
				t.Fatalf("policyDecisionForEntry(%+v) = %q, want %q", tc.entry, got, tc.want)
			}
		})
	}
}

func TestTrafficSignatureIncludesAllowedHosts(t *testing.T) {
	base := sbx.PolicyLog{AllowedHosts: []sbx.LogEntry{{VMName: "box", Host: "a.test", Rule: "r1", ProxyType: "http", LastSeen: "t1", CountSince: 1}}}
	changedRule := sbx.PolicyLog{AllowedHosts: []sbx.LogEntry{{VMName: "box", Host: "a.test", Rule: "r2", ProxyType: "http", LastSeen: "t1", CountSince: 1}}}
	changedProxy := sbx.PolicyLog{AllowedHosts: []sbx.LogEntry{{VMName: "box", Host: "a.test", Rule: "r1", ProxyType: "https", LastSeen: "t1", CountSince: 1}}}

	if trafficSignature(base) == trafficSignature(changedRule) {
		t.Fatal("trafficSignature ignored AllowedHosts Rule change")
	}
	if trafficSignature(base) == trafficSignature(changedProxy) {
		t.Fatal("trafficSignature ignored AllowedHosts ProxyType change")
	}
}
