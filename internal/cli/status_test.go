package cli

import (
	"strings"
	"testing"

	"github.com/JLugagne/sandwarden/internal/fleet"
)

func TestStatusNonJSONMissingDaemonFailsAndUsesStderr(t *testing.T) {
	env := newCLIEnv(t)
	mustCreateSandbox(t, env.fleet(t), "ghost", fleet.SandboxApp{})

	stdout, stderr, err := env.execute(t, "status", "ghost")
	if err == nil {
		t.Fatalf("expected status to fail for a sandbox missing from the daemon:\n%s", stdout)
	}
	if strings.Contains(stdout, "not in daemon") {
		t.Fatalf("missing-daemon error must not go to stdout:\n%s", stdout)
	}
	mustContain(t, stderr, "not in daemon")
}
