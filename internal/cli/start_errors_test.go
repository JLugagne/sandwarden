package cli

import (
	"testing"

	"github.com/JLugagne/sandwarden/internal/fleet"
)

func TestStartFailsWhenApplyReportsErrorsAndContinues(t *testing.T) {
	env := newCLIEnv(t, "broken", "ok")
	fl := env.fleet(t)
	mustCreateSandbox(t, fl, "broken", fleet.SandboxApp{
		Mounts: []fleet.MountRef{{HostPath: "/tmp/broken-host", TargetPath: "/broken", ReadOnly: true}},
	})
	mustCreateSandbox(t, fl, "ok", fleet.SandboxApp{})

	stdout, _, err := env.execute(t, "start", "broken", "ok")
	if err == nil {
		t.Fatalf("expected start to fail on apply errors:\n%s", stdout)
	}
	mustContain(t, stdout, "broken: started")
	mustContain(t, stdout, "error:")
	mustContain(t, stdout, "ok: started")
}

func TestRestartFailsWhenApplyReportsErrors(t *testing.T) {
	env := newCLIEnv(t, "broken")
	fl := env.fleet(t)
	mustCreateSandbox(t, fl, "broken", fleet.SandboxApp{
		Mounts: []fleet.MountRef{{HostPath: "/tmp/broken-host", TargetPath: "/broken", ReadOnly: true}},
	})

	stdout, _, err := env.execute(t, "restart", "broken")
	if err == nil {
		t.Fatalf("expected restart to fail on apply errors:\n%s", stdout)
	}
	mustContain(t, stdout, "broken: restarted")
}
