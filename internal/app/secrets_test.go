package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/JLugagne/sandwarden/internal/sbx"
)

func TestSetSandboxSecretNotifiesSandboxDetail(t *testing.T) {
	stub := filepath.Join(t.TempDir(), "fake-sbx")
	content := "#!/bin/sh\ncase \"$*\" in\n  \"secret ls --json\") printf '{\"secrets\":[],\"custom_secrets\":[]}' ;;\nesac\nexit 0\n"
	if err := os.WriteFile(stub, []byte(content), 0o755); err != nil {
		t.Fatalf("write fake sbx: %v", err)
	}
	t.Setenv("SBX_BINARY", stub)

	ctx := context.Background()
	a, _ := newTestApp(t, "box")
	events, unsubscribe := a.Hub.Subscribe()
	defer unsubscribe()

	if err := a.SetServiceSecret(ctx, sbx.ServiceSecretSpec{Service: "github", Scope: "box", Value: "dummy"}); err != nil {
		t.Fatalf("set secret: %v", err)
	}
	waitForTopic(t, events, TopicSandbox("box"))
}

func TestRemoveSandboxSecretNotifiesSandboxDetail(t *testing.T) {
	stub := filepath.Join(t.TempDir(), "fake-sbx")
	content := "#!/bin/sh\ncase \"$*\" in\n  \"secret ls --json\") printf '{\"secrets\":[],\"custom_secrets\":[]}' ;;\nesac\nexit 0\n"
	if err := os.WriteFile(stub, []byte(content), 0o755); err != nil {
		t.Fatalf("write fake sbx: %v", err)
	}
	t.Setenv("SBX_BINARY", stub)

	ctx := context.Background()
	a, _ := newTestApp(t, "box")
	events, unsubscribe := a.Hub.Subscribe()
	defer unsubscribe()

	if err := a.RemoveSecret(ctx, "box", "github"); err != nil {
		t.Fatalf("remove secret: %v", err)
	}
	waitForTopic(t, events, TopicSandbox("box"))
}

func TestListSecretsTranslatesHostOnlyAndReturnsNonNilSlices(t *testing.T) {
	stub := filepath.Join(t.TempDir(), "fake-sbx")
	content := `#!/bin/sh
case "$*" in
  "secret ls --json") printf '{"secrets":[{"scope":"host-only","type":"registry","name":"ghcr.io","secret":"***"},{"scope":"global","type":"service","name":"github","secret":"***"},{"scope":"box","type":"service","name":"openai","secret":"***"}],"custom_secrets":[]}' ;;
esac
exit 0
`
	if err := os.WriteFile(stub, []byte(content), 0o755); err != nil {
		t.Fatalf("write fake sbx: %v", err)
	}
	t.Setenv("SBX_BINARY", stub)

	ctx := context.Background()
	a, _ := newTestApp(t, "box")

	hostOnly, err := a.ListSecrets(ctx, "host-only")
	if err != nil {
		t.Fatalf("ListSecrets host-only: %v", err)
	}
	if len(hostOnly.Stored) != 1 || hostOnly.Stored[0].Name != "ghcr.io" {
		t.Fatalf("host-only stored = %+v, want only ghcr.io", hostOnly.Stored)
	}
	if hostOnly.Custom == nil {
		t.Fatal("host-only Custom slice is nil; want non-nil empty slice")
	}

	global, err := a.ListSecrets(ctx, "global")
	if err != nil {
		t.Fatalf("ListSecrets global: %v", err)
	}
	if len(global.Stored) != 1 || global.Stored[0].Name != "github" {
		t.Fatalf("global stored = %+v, want only github", global.Stored)
	}

	none, err := a.ListSecrets(ctx, "missing")
	if err != nil {
		t.Fatalf("ListSecrets missing: %v", err)
	}
	if none.Stored == nil || none.Custom == nil {
		t.Fatalf("empty filtered slices must be non-nil: %+v", none)
	}
}
