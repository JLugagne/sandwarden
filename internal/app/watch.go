package app

import (
	"context"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/JLugagne/sandwarden/internal/fleet"
	"github.com/JLugagne/sandwarden/internal/sbx"
)

// Start launches the background watchers. It returns immediately; they run until
// ctx is cancelled.
func (a *App) Start(ctx context.Context) {
	a.mu.Lock()
	a.rootCtx = ctx
	a.mu.Unlock()
	go func() {
		<-ctx.Done()
		a.notifier.Stop()
	}()
	go a.repopulateCatalogs(ctx)
	go a.watchEvents(ctx)
	go a.pollBlocked(ctx)
	go a.watchStats(ctx)
}

// Traffic returns the proxy's current allowed/blocked host log.
func (a *App) Traffic(ctx context.Context) (sbx.PolicyLog, error) {
	return a.Sbx.PolicyLog(ctx)
}

func (a *App) pollBlocked(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	a.checkBlocked(ctx, true)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.checkBlocked(ctx, false)
		}
	}
}

// checkBlocked fetches the policy log and publishes a blocked event for each
// newly seen denied host that no explicit non-catch-all policy rule already
// covers. When seed is true (or before the first successful snapshot has been
// seeded), it records the current hosts without notifying, so startup does not
// replay old blocks regardless of whether pollBlocked or watchEvents runs first.
func (a *App) checkBlocked(ctx context.Context, seed bool) {
	a.blockMu.Lock()
	defer a.blockMu.Unlock()
	log, err := a.Sbx.PolicyLog(ctx)
	if err != nil {
		return
	}
	rules, rulesErr := a.Sbx.ListPolicyRules(ctx, "")
	sig := trafficSignature(log)
	a.mu.Lock()
	effectiveSeed := seed || !a.blockedSeeded
	a.blockedSeeded = true
	changed := sig != a.lastLogSig
	a.lastLogSig = sig
	present := make(map[string]bool, len(log.BlockedHosts))
	var notifications []Event
	for _, e := range log.BlockedHosts {
		key := e.VMName + "\x00" + e.Host
		present[key] = true
		if a.seenBlocked[key] {
			continue
		}
		a.seenBlocked[key] = true
		if effectiveSeed {
			continue
		}
		if rulesErr == nil && policyDecisionForEntry(rules, e) != "" {
			continue
		}
		notifications = append(notifications, EventFor(TopicBlocked, BlockedEvent{
			Host:       e.Host,
			Sandbox:    e.VMName,
			ProxyType:  e.ProxyType,
			Rule:       e.Rule,
			CountSince: e.CountSince,
			At:         time.Now().UTC().Format(time.RFC3339),
		}))
	}
	for key := range a.seenBlocked {
		if !present[key] {
			delete(a.seenBlocked, key)
		}
	}
	a.mu.Unlock()

	for _, ev := range notifications {
		a.Hub.Publish(ev)
	}
	if changed {
		a.Notify(TopicTraffic)
	}
}

func (a *App) watchEvents(ctx context.Context) {
	types := []string{sbx.EventTypeLifecycle, sbx.EventTypePorts, sbx.EventTypePolicy}
	failures := 0
	for ctx.Err() == nil {
		received := false
		err := a.Sbx.StreamEvents(ctx, types, func(ev sbx.Event) error {
			received = true
			a.handleDaemonEvent(ctx, ev)
			return nil
		})
		if ctx.Err() != nil {
			return
		}
		if err == nil || received {
			failures = 0
		} else {
			failures++
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(eventRetryDelay(failures)):
		}
	}
}

func (a *App) handleDaemonEvent(ctx context.Context, ev sbx.Event) {
	if strings.HasPrefix(ev.Type, "policy.") {
		a.checkBlocked(ctx, false)
		a.Notify(TopicPolicyRules)
		if ev.SandboxName != "" {
			a.Notify(TopicSandbox(ev.SandboxName))
		}
		return
	}
	if !strings.HasPrefix(ev.Type, "sandbox.") {
		return
	}
	a.Notify(TopicSandboxes)
	if ev.SandboxName != "" {
		a.Notify(TopicSandbox(ev.SandboxName))
	}
}

const (
	eventRetryBase = 2 * time.Second
	eventRetryMax  = 30 * time.Second
)

func eventRetryDelay(failures int) time.Duration {
	if failures >= 5 {
		return eventRetryMax
	}
	return min(eventRetryBase<<failures, eventRetryMax)
}

// trafficSignature fingerprints the proxy log so unchanged polls do not push
// redundant snapshots to every viewer.
func trafficSignature(log sbx.PolicyLog) string {
	var b strings.Builder
	for i, entries := range [][]sbx.LogEntry{log.BlockedHosts, log.AllowedHosts} {
		if i > 0 {
			b.WriteByte(2)
		}
		for _, e := range entries {
			b.WriteString(e.VMName)
			b.WriteByte(0)
			b.WriteString(e.Host)
			b.WriteByte(0)
			b.WriteString(e.Rule)
			b.WriteByte(0)
			b.WriteString(e.ProxyType)
			b.WriteByte(0)
			b.WriteString(e.LastSeen)
			b.WriteByte(0)
			b.WriteString(strconv.Itoa(e.CountSince))
			b.WriteByte(1)
		}
	}
	return b.String()
}

func barePolicyHost(host string) string {
	h := strings.TrimSpace(strings.ToLower(host))
	if idx := strings.Index(h, "://"); idx >= 0 {
		h = h[idx+3:]
	}
	if idx := strings.IndexByte(h, '/'); idx >= 0 {
		h = h[:idx]
	}
	if idx := strings.LastIndexByte(h, ':'); idx >= 0 {
		if _, err := strconv.Atoi(h[idx+1:]); err == nil {
			h = h[:idx]
		}
	}
	return h
}

func isCatchAllResource(resource string) bool {
	want := barePolicyHost(resource)
	return want == "*" || want == "**"
}

func isHTTPPolicyRule(rule sbx.PolicyRule) bool {
	decision := strings.ToLower(strings.TrimSpace(rule.Decision))
	if strings.HasPrefix(decision, "http-") || strings.HasPrefix(decision, "http_") {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(rule.ResourceType), "http")
}

func isURLPathResource(resource string) bool {
	s := strings.TrimSpace(strings.ToLower(resource))
	if idx := strings.Index(s, "://"); idx >= 0 {
		s = s[idx+3:]
	}
	return strings.ContainsRune(s, '/')
}

func hostMatchesPolicy(pattern, host string) bool {
	want := barePolicyHost(pattern)
	got := barePolicyHost(host)
	if want == "*" || want == "**" {
		return true
	}
	if strings.HasPrefix(want, "**.") {
		return strings.HasSuffix(got, want[2:])
	}
	if strings.HasPrefix(want, "*.") {
		return strings.HasSuffix(got, want[1:])
	}
	return want == got
}

func policyRuleAppliesTo(rule sbx.PolicyRule, sandbox string) bool {
	if sid := strings.TrimSpace(rule.SandboxID); sid != "" {
		return sandboxMatches(sid, sandbox)
	}
	if strings.EqualFold(strings.TrimSpace(rule.Scope), "global") {
		return true
	}
	if target := strings.TrimSpace(rule.AppliesTo); target != "" {
		return sandboxMatches(target, sandbox)
	}
	return true
}

// policyDecisionForEntry mirrors the frontend classifyTraffic rule matching:
// catch-all patterns (*, **), disabled/inactive rules, and HTTP/path rules do
// not count as explicit host-level decisions, so hosts blocked only by a
// catch-all or default-deny stay pending and still notify.
func policyDecisionForEntry(rules []sbx.PolicyRule, entry sbx.LogEntry) string {
	allowed := false
	for _, rule := range rules {
		status := strings.ToLower(strings.TrimSpace(rule.Status))
		if status == "disabled" || status == "inactive" {
			continue
		}
		if isHTTPPolicyRule(rule) {
			continue
		}
		if !policyRuleAppliesTo(rule, entry.VMName) {
			continue
		}
		matched := false
		for _, res := range rule.Resources {
			if isCatchAllResource(res) || isURLPathResource(res) {
				continue
			}
			if hostMatchesPolicy(res, entry.Host) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		decision := strings.ToLower(rule.Decision)
		if strings.Contains(decision, "deny") {
			return "deny"
		}
		if strings.Contains(decision, "allow") {
			allowed = true
		}
	}
	if allowed {
		return "allow"
	}
	return ""
}

// catalogSweepConcurrency bounds how many store checkouts run at once during
// the startup catalog sweep.
const catalogSweepConcurrency = 4

// repopulateCatalogs re-runs checkout and discovery for every registered store
// whose catalog has no rows or whose checkout directory disappeared, so a
// fresh or reset index heals itself without a manual refresh per store.
// Failures are recorded on the store's sync state, exactly like a manual
// Refresh, and never abort the sweep or startup.
func (a *App) repopulateCatalogs(ctx context.Context) {
	type storeSyncer struct {
		kind fleet.StoreKind
		sync func(context.Context, *fleet.StoreReg) (*fleet.StoreReg, error)
	}
	syncers := []storeSyncer{
		{kind: fleet.StoreKits, sync: a.syncKitStore},
	}
	sem := make(chan struct{}, catalogSweepConcurrency)
	var wg sync.WaitGroup
	stale := false
	for _, syncer := range syncers {
		counts, err := a.Store.CatalogSizes(ctx, string(syncer.kind))
		if err != nil {
			continue
		}
		for _, reg := range a.Fleet.Stores(syncer.kind) {
			if !catalogStale(syncer.kind, reg, counts[reg.Slug]) {
				continue
			}
			stale = true
			wg.Add(1)
			sem <- struct{}{}
			go func() {
				defer wg.Done()
				defer func() { <-sem }()
				_, _ = syncer.sync(ctx, reg)
			}()
		}
	}
	wg.Wait()
	if !stale {
		return
	}
	a.Notify(TopicKits)
}

// catalogStale reports whether a store needs a checkout and discovery pass:
// its catalog has no rows or its checkout directory is gone.
func catalogStale(kind fleet.StoreKind, reg *fleet.StoreReg, rows int) bool {
	if rows == 0 {
		return true
	}
	info, err := os.Stat(storeCheckoutPath(kind, reg.Slug))
	return err != nil || !info.IsDir()
}
