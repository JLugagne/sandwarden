package fleet

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildSbxenv(t *testing.T) {
	spec := NewMixin("")
	spec.Requires = &SpecRequires{Agent: "claude"}
	spec.Environment = &SpecEnv{Variables: map[string]string{
		"Z_VAR": "last",
		"A_VAR": "first",
		"EMPTY": "",
	}}
	app := SandboxApp{
		Create: &SandboxCreate{
			Workspaces: []string{"/home/you/main", "/home/you/extra:/srv/extra", "/home/you/ro:ro"},
			Clone:      true,
			Kits:       []string{"./mykit", "ghcr.io/org/tool:1.0"},
			KitArgs:    []string{"repo=acme/app", "mykit.branch=main"},
			Publish:    []string{"3000:3000", "5353/udp", "127.0.0.1:8080:8080"},
		},
	}
	doc, report := BuildSbxenv("web-dev", spec, app)
	if doc.SchemaVersion != SbxenvSchemaVersion || doc.Name != "web-dev" || doc.Agent != "claude" {
		t.Fatalf("unexpected header: %+v", doc)
	}
	if doc.Workspace == nil || doc.Workspace.Path != "/home/you/main" || !doc.Workspace.Clone {
		t.Fatalf("unexpected workspace: %+v", doc.Workspace)
	}
	if len(doc.AdditionalWorkspaces) != 1 || doc.AdditionalWorkspaces[0].Path != "/home/you/extra" || doc.AdditionalWorkspaces[0].Target != "/srv/extra" {
		t.Fatalf("unexpected additional workspaces: %+v", doc.AdditionalWorkspaces)
	}
	if len(doc.Env) != 2 || doc.Env[0].Key != "A_VAR" || doc.Env[1].Key != "Z_VAR" {
		t.Fatalf("env should be sorted without bare keys: %+v", doc.Env)
	}
	if len(doc.Ports) != 2 || doc.Ports[0].Host != 3000 || doc.Ports[1].Protocol != "udp" {
		t.Fatalf("unexpected ports: %+v", doc.Ports)
	}
	if len(doc.Kits) != 2 {
		t.Fatalf("expected 2 kits, got %d", len(doc.Kits))
	}
	if len(report) == 0 {
		t.Fatal("expected unsupported fields to be reported")
	}
}

func TestSbxenvRoundTripLoadAndWrite(t *testing.T) {
	dir := t.TempDir()
	f, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	spec := NewMixin("")
	spec.Requires = &SpecRequires{Agent: "claude"}
	spec.Environment = &SpecEnv{Variables: map[string]string{"MODE": "dev"}}
	app := SandboxApp{
		Create: &SandboxCreate{
			Workspaces: []string{"/home/you/src", "/home/you/docs:/docs"},
			Clone:      true,
			Kits:       []string{"ghcr.io/org/base:1.0"},
			KitArgs:    []string{"base.channel=stable"},
			Publish:    []string{"8080:3000/tcp"},
			CPUs:       4,
		},
		RunArgs: "--model opus",
	}
	created, err := f.CreateSandbox("dev-box", spec, app)
	if err != nil {
		t.Fatalf("CreateSandbox: %v", err)
	}
	if !fileExists(filepath.Join(created.Dir, sbxenvFile)) {
		t.Fatal("expected sbxenv.yaml to be written")
	}
	if !fileExists(filepath.Join(created.Dir, sidecarFile)) {
		t.Fatal("expected sandwarden.yaml to be written")
	}
	if fileExists(filepath.Join(created.Dir, specFile)) {
		t.Fatal("did not expect spec.yaml when no legacy kit-only fields exist")
	}

	f2, err := Open(dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	got, ok := f2.Sandbox("dev-box")
	if !ok {
		t.Fatal("sandbox not found after reload")
	}
	if got.Sbxenv == nil || got.Sbxenv.Agent != "claude" || got.Sbxenv.Name != "dev-box" {
		t.Fatalf("sbxenv not loaded: %+v", got.Sbxenv)
	}
	if got.Spec.Agent() != "claude" || got.Spec.Env()["MODE"] != "dev" {
		t.Fatalf("spec not hydrated from sbxenv: %+v", got.Spec)
	}
	if got.App.Create == nil || !got.App.Create.Clone || got.App.Create.CPUs != 4 {
		t.Fatalf("sidecar delta or create hydration mismatch: %+v", got.App.Create)
	}
	if len(got.App.Create.Workspaces) != 2 || got.App.Create.Workspaces[0] != "/home/you/src" || got.App.Create.Workspaces[1] != "/home/you/docs:/docs" {
		t.Fatalf("workspaces mismatch: %+v", got.App.Create.Workspaces)
	}
	if len(got.App.Create.Publish) != 1 || got.App.Create.Publish[0] != "8080:3000/tcp" {
		t.Fatalf("publish mismatch: %+v", got.App.Create.Publish)
	}
	if got.App.RunArgs != "--model opus" {
		t.Fatalf("runArgs delta lost: %q", got.App.RunArgs)
	}
}

func TestLegacySpecFallbackAndMigrateSandbox(t *testing.T) {
	dir := t.TempDir()
	sbDir := filepath.Join(dir, sandboxesDir, "legacy-box")
	if err := os.MkdirAll(sbDir, 0o755); err != nil {
		t.Fatal(err)
	}
	specYAML := strings.Join([]string{
		`schemaVersion: "2"`,
		`kind: mixin`,
		`name: legacy-box`,
		`displayName: legacy-box`,
		`requires:`,
		`  agent: claude`,
		`environment:`,
		`  variables:`,
		`    FOO: bar`,
		``,
	}, "\n")
	sidecarYAML := "sandbox: legacy-box\nrunArgs: --verbose\n"
	if err := os.WriteFile(filepath.Join(sbDir, specFile), []byte(specYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sbDir, sidecarFile), []byte(sidecarYAML), 0o644); err != nil {
		t.Fatal(err)
	}

	f, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got, ok := f.Sandbox("legacy-box")
	if !ok {
		t.Fatal("legacy sandbox not loaded")
	}
	if got.Sbxenv == nil || got.Sbxenv.Agent != "claude" || got.Sbxenv.Name != "legacy-box" {
		t.Fatalf("expected in-memory Sbxenv from legacy spec: %+v", got.Sbxenv)
	}
	if fileExists(filepath.Join(sbDir, sbxenvFile)) {
		t.Fatal("loading legacy sandbox must not write sbxenv.yaml automatically")
	}

	changed, err := f.MigrateSandbox("legacy-box")
	if err != nil {
		t.Fatalf("MigrateSandbox: %v", err)
	}
	if !changed {
		t.Fatal("expected first MigrateSandbox call to report a conversion")
	}
	if !fileExists(filepath.Join(sbDir, sbxenvFile)) {
		t.Fatal("expected sbxenv.yaml after migrate")
	}
	if fileExists(filepath.Join(sbDir, specFile)) {
		t.Fatal("expected legacy spec.yaml to be removed after migrate")
	}
	changed, err = f.MigrateSandbox("legacy-box")
	if err != nil {
		t.Fatalf("second MigrateSandbox: %v", err)
	}
	if changed {
		t.Fatal("expected second MigrateSandbox call to be a no-op")
	}
	if got := f.CheckStaleness(); got.Stale {
		t.Fatalf("fleet must not be stale after MigrateSandbox: %+v", got)
	}

	f2, err := Open(dir)
	if err != nil {
		t.Fatalf("reopen after migrate: %v", err)
	}
	migrated, ok := f2.Sandbox("legacy-box")
	if !ok {
		t.Fatal("migrated sandbox not found after reload")
	}
	if migrated.Spec.Agent() != "claude" || migrated.Spec.Env()["FOO"] != "bar" || migrated.App.RunArgs != "--verbose" {
		t.Fatalf("migrated sandbox lost data: spec=%+v app=%+v", migrated.Spec, migrated.App)
	}
}
