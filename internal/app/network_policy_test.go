package app

import (
	"bytes"
	"context"
	"testing"

	"github.com/JLugagne/sandwarden/internal/sbx"
)

func TestCreateSandboxAppliesNetworkPolicy(t *testing.T) {
	a, fake := newTestApp(t)
	newFakeSbx(t)

	req := CreateRequest{Opts: sbx.CreateOptions{
		Agent:         "claude",
		Name:          "box",
		NetworkPolicy: sbx.NetworkPolicyClosed,
	}}
	var out bytes.Buffer
	if err := a.CreateSandbox(context.Background(), req, &out); err != nil {
		t.Fatalf("CreateSandbox: %v", err)
	}

	actions := fake.appliedActions()
	if len(actions) != 1 {
		t.Fatalf("policy actions = %+v, want one deny for the new sandbox; output: %s", actions, out.String())
	}
	if actions[0].Action != "deny" || actions[0].SandboxID != "box" || len(actions[0].Resources) != 1 || actions[0].Resources[0] != "**" {
		t.Fatalf("policy action = %+v, want a sandbox-scoped deny **", actions[0])
	}

	cfg, ok := a.Fleet.SandboxByName("box")
	if !ok || cfg.App.Create == nil {
		t.Fatal("sandbox config was not recorded")
	}
	if cfg.App.Create.NetworkPolicy != "closed" {
		t.Fatalf("recorded network policy = %q, want closed", cfg.App.Create.NetworkPolicy)
	}
}

func TestCreateSandboxBalancedAddsNoPolicyRule(t *testing.T) {
	a, fake := newTestApp(t)
	newFakeSbx(t)

	req := CreateRequest{Opts: sbx.CreateOptions{
		Agent:         "claude",
		Name:          "box",
		NetworkPolicy: sbx.NetworkPolicyBalanced,
	}}
	if err := a.CreateSandbox(context.Background(), req, &bytes.Buffer{}); err != nil {
		t.Fatalf("CreateSandbox: %v", err)
	}
	if actions := fake.appliedActions(); len(actions) != 0 {
		t.Fatalf("policy actions = %+v, balanced must not mutate the daemon", actions)
	}
}
