package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const doctorSecret = "sk-ant-api03-BBBBCCCCDDDDEEEEFFFFGGGGHHHHIIII"

func writeDoctorFixture(t *testing.T, env *cliEnv, slug, spec, sidecar string) {
	t.Helper()
	dir := filepath.Join(env.opts.ConfigDir, "sandboxes", slug)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", slug, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "spec.yaml"), []byte(spec), 0o644); err != nil {
		t.Fatalf("write spec %s: %v", slug, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sandwarden.yaml"), []byte(sidecar), 0o644); err != nil {
		t.Fatalf("write sidecar %s: %v", slug, err)
	}
}

func TestDoctorReportsSecretEnvValuesWithoutPrintingThem(t *testing.T) {
	env := newCLIEnv(t)
	writeDoctorFixture(t, env, "leaky", `schemaVersion: "2"
kind: mixin
name: leaky
environment:
  variables:
    ANTHROPIC_API_KEY: `+doctorSecret+`
    LOG_LEVEL: debug
`, "sandbox: leaky\n")
	writeDoctorFixture(t, env, "clean", `schemaVersion: "2"
kind: mixin
name: clean
environment:
  variables:
    NODE_ENV: development
    PROXY: https://proxy:8080
`, "sandbox: clean\n")

	stdout, _, err := env.execute(t, "doctor")
	if err == nil {
		t.Fatalf("doctor exited zero despite a secret-looking value:\n%s", stdout)
	}
	mustContain(t, stdout, "sandbox leaky: spec.yaml:6: ANTHROPIC_API_KEY looks like a secret")
	if strings.Contains(stdout, doctorSecret) {
		t.Fatalf("doctor printed the secret value:\n%s", stdout)
	}
	if strings.Contains(stdout, "clean:") {
		t.Fatalf("doctor flagged a clean sandbox:\n%s", stdout)
	}
}

func TestDoctorExitsZeroWhenNoSecretsFound(t *testing.T) {
	env := newCLIEnv(t)
	writeDoctorFixture(t, env, "clean", `schemaVersion: "2"
kind: mixin
name: clean
environment:
  variables:
    NODE_ENV: development
`, "sandbox: clean\n")

	stdout, _, err := env.execute(t, "doctor")
	if err != nil {
		t.Fatalf("doctor failed on a clean fleet: %v\n%s", err, stdout)
	}
	mustContain(t, stdout, "no likely secrets found")
}

func TestDoctorReportsSbxVersionAndCompatibility(t *testing.T) {
	env := newCLIEnv(t)
	t.Setenv("FAKE_SBX_VERSION", "sbx version: v0.43.0 abcdef")
	writeDoctorFixture(t, env, "web", `schemaVersion: "2"
kind: mixin
name: web
requires:
  agent: claude
environment:
  variables:
    NODE_ENV: development
`, "sandbox: web\ncreate:\n  workspaces:\n    - /host/project:/srv/project\n")

	stdout, _, err := env.execute(t, "doctor")
	if err != nil {
		t.Fatalf("doctor failed on a compatible-but-old sbx: %v\n%s", err, stdout)
	}
	mustContain(t, stdout, "installed sbx is v0.43.0")
	mustContain(t, stdout, "sbx compatibility: sandbox web: workspace mount target (create.workspaces) requires sbx v0.51.0")
}

func TestDoctorReportsDaemonRestartRequired(t *testing.T) {
	env := newCLIEnv(t)
	t.Setenv("FAKE_SBX_VERSION", "sbx version: v0.54.1 abcdef")
	t.Setenv("FAKE_SBX_SERVER_JSON", `{"state":"running","version":"v0.43.0"}`)
	writeDoctorFixture(t, env, "clean", `schemaVersion: "2"
kind: mixin
name: clean
environment:
  variables:
    NODE_ENV: development
`, "sandbox: clean\n")

	stdout, _, err := env.execute(t, "doctor")
	if err == nil {
		t.Fatalf("doctor exited zero despite a daemon restart being required:\n%s", stdout)
	}
	mustContain(t, stdout, "sbx CLI is v0.54.1")
	mustContain(t, stdout, "sbx daemon is v0.43.0")
	mustContain(t, stdout, "sandboxd must restart")
}

func TestDoctorReportsUnknownSbxVersion(t *testing.T) {
	env := newCLIEnv(t)
	t.Setenv("FAKE_SBX_VERSION", "sbx version: dev-abc")
	writeDoctorFixture(t, env, "clean", `schemaVersion: "2"
kind: mixin
name: clean
environment:
  variables:
    NODE_ENV: development
`, "sandbox: clean\n")

	stdout, _, err := env.execute(t, "doctor")
	if err != nil {
		t.Fatalf("doctor failed: %v\n%s", err, stdout)
	}
	mustContain(t, stdout, "installed sbx version is unknown")
}

func TestDoctorScansSbxenvEnvValues(t *testing.T) {
	env := newCLIEnv(t)
	dir := filepath.Join(env.opts.ConfigDir, "sandboxes", "leaky")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	sbxenv := "schemaVersion: 1\nagent: claude\nname: leaky\nenv:\n  ANTHROPIC_API_KEY: " + doctorSecret + "\n"
	if err := os.WriteFile(filepath.Join(dir, "sbxenv.yaml"), []byte(sbxenv), 0o644); err != nil {
		t.Fatalf("write sbxenv: %v", err)
	}

	stdout, _, err := env.execute(t, "doctor")
	if err == nil {
		t.Fatalf("doctor exited zero despite a secret in sbxenv.yaml:\n%s", stdout)
	}
	mustContain(t, stdout, "sandbox leaky: sbxenv.yaml:5: ANTHROPIC_API_KEY looks like a secret")
	if strings.Contains(stdout, doctorSecret) {
		t.Fatalf("doctor printed the secret value:\n%s", stdout)
	}
}

func TestDoctorFailsOnUnreadableSpec(t *testing.T) {
	env := newCLIEnv(t)
	dir := filepath.Join(env.opts.ConfigDir, "sandboxes", "broken")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	// A directory where spec.yaml is expected makes os.ReadFile fail.
	if err := os.Mkdir(filepath.Join(dir, "spec.yaml"), 0o755); err != nil {
		t.Fatalf("mkdir spec path: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sbxenv.yaml"), []byte("schemaVersion: 1\nagent: claude\nname: broken\n"), 0o644); err != nil {
		t.Fatalf("write sbxenv: %v", err)
	}

	_, stderr, err := env.execute(t, "doctor")
	if err == nil {
		t.Fatal("doctor exited zero on a spec read error")
	}
	mustContain(t, stderr, "broken")
}
