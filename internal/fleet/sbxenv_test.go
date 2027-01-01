package fleet

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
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

func TestMigrateSandboxKeepsSpecWithLegacyFields(t *testing.T) {
	dir := t.TempDir()
	sbDir := filepath.Join(dir, sandboxesDir, "legacy-rich")
	if err := os.MkdirAll(sbDir, 0o755); err != nil {
		t.Fatal(err)
	}
	specYAML := strings.Join([]string{
		`schemaVersion: "2"`,
		`kind: mixin`,
		`name: legacy-rich`,
		`displayName: legacy-rich`,
		`description: keep me`,
		`requires:`,
		`  agent: claude`,
		`permissions:`,
		`  network:`,
		`    deny:`,
		`      - telemetry.example.com`,
		``,
	}, "\n")
	sidecarYAML := "sandbox: legacy-rich\n"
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
	changed, err := f.MigrateSandbox("legacy-rich")
	if err != nil {
		t.Fatalf("MigrateSandbox: %v", err)
	}
	if !changed {
		t.Fatal("expected migration to run")
	}
	if !fileExists(filepath.Join(sbDir, sbxenvFile)) {
		t.Fatal("expected sbxenv.yaml")
	}
	if !fileExists(filepath.Join(sbDir, specFile)) {
		t.Fatal("expected spec.yaml to be kept when legacy fields exist")
	}

	f2, err := Open(dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	got, ok := f2.Sandbox("legacy-rich")
	if !ok {
		t.Fatal("sandbox lost after migrate")
	}
	if got.Spec.Description != "keep me" || len(got.Spec.NetworkDeny()) != 1 {
		t.Fatalf("legacy spec fields lost: %+v", got.Spec)
	}
}

func TestSbxenvAuthoritativeClearsDeletedItems(t *testing.T) {
	sb := &Sandbox{
		Slug: "auth-box",
		Sbxenv: &Sbxenv{
			SchemaVersion: SbxenvSchemaVersion,
			Name:          "auth-box",
			Agent:         "claude",
		},
		Spec: NewMixin("auth-box"),
		App: SandboxApp{
			Sandbox: "auth-box",
			Create: &SandboxCreate{
				Workspaces: []string{"/home/you/src", "/home/you/ro:ro"},
				Clone:      true,
				Kits:       []string{"ghcr.io/org/base:1.0"},
				KitArgs:    []string{"base.channel=stable"},
				Publish:    []string{"8080:8080", "127.0.0.1:9090:9090"},
			},
		},
	}
	ApplySbxenvToSandbox(sb)
	if sb.App.Create.Clone {
		t.Fatal("clone must be cleared when workspace is removed from sbxenv")
	}
	if len(sb.App.Create.Workspaces) != 1 || sb.App.Create.Workspaces[0] != "/home/you/ro:ro" {
		t.Fatalf("expected only read-only workspace to remain, got %v", sb.App.Create.Workspaces)
	}
	if len(sb.App.Create.Kits) != 0 {
		t.Fatalf("kits must be cleared when absent from sbxenv, got %v", sb.App.Create.Kits)
	}
	if len(sb.App.Create.Publish) != 1 || sb.App.Create.Publish[0] != "127.0.0.1:9090:9090" {
		t.Fatalf("expected only host-IP-bound publish entry to remain, got %v", sb.App.Create.Publish)
	}

	// Removing the last arg from a kit still present in sbxenv must clear KitArgs.
	sb2 := &Sandbox{
		Slug: "arg-box",
		Sbxenv: &Sbxenv{
			SchemaVersion: SbxenvSchemaVersion,
			Name:          "arg-box",
			Agent:         "claude",
			Kits:          []any{"ghcr.io/org/base:1.0"},
		},
		Spec: NewMixin("arg-box"),
		App: SandboxApp{
			Sandbox: "arg-box",
			Create: &SandboxCreate{
				Kits:    []string{"ghcr.io/org/base:1.0"},
				KitArgs: []string{"base.channel=stable"},
			},
		},
	}
	ApplySbxenvToSandbox(sb2)
	if len(sb2.App.Create.KitArgs) != 0 {
		t.Fatalf("deleted kit arg must not be resurrected, got %v", sb2.App.Create.KitArgs)
	}

	// clone: true without any writable workspace cannot be expressed in sbxenv.yaml
	// and must survive reload from sandwarden.yaml.
	sb3 := &Sandbox{
		Slug: "clone-only-box",
		Sbxenv: &Sbxenv{
			SchemaVersion: SbxenvSchemaVersion,
			Name:          "clone-only-box",
			Agent:         "claude",
		},
		Spec: NewMixin("clone-only-box"),
		App: SandboxApp{
			Sandbox: "clone-only-box",
			Create:  &SandboxCreate{Clone: true},
		},
	}
	ApplySbxenvToSandbox(sb3)
	if !sb3.App.Create.Clone {
		t.Fatal("clone-only sidecar setting must be preserved when no writable workspace exists")
	}
}

func TestSbxenvKitArgMatchingDottedKitName(t *testing.T) {
	c := &SandboxCreate{
		Kits:    []string{"ghcr.io/org/my.tool:1.0"},
		KitArgs: []string{"my.tool.branch=main", "ghcr.io/org/my.tool:1.0.strict=true"},
	}
	var report []string
	kits := sbxenvKits(c, &report)
	if len(report) != 0 {
		t.Fatalf("unexpected report: %v", report)
	}
	entry, ok := kits[0].(SbxenvKitEntry)
	if !ok {
		t.Fatalf("expected SbxenvKitEntry, got %T", kits[0])
	}
	if len(entry.Args) != 2 {
		t.Fatalf("expected 2 args, got %+v", entry.Args)
	}
	if entry.Args[0].Key != "branch" || entry.Args[0].Value != "main" {
		t.Fatalf("unexpected arg[0]: %+v", entry.Args[0])
	}
	if entry.Args[1].Key != "strict" || entry.Args[1].Value != "true" {
		t.Fatalf("unexpected arg[1]: %+v", entry.Args[1])
	}
}

func TestSbxenvNilScalarBecomesEmptyString(t *testing.T) {
	sb := &Sandbox{
		Slug: "nil-box",
		Sbxenv: &Sbxenv{
			SchemaVersion: SbxenvSchemaVersion,
			Name:          "nil-box",
			Agent:         "claude",
			Env:           yaml.MapSlice{{Key: "EMPTY", Value: nil}},
			Kits: []any{
				yaml.MapSlice{
					{Key: "source", Value: nil},
					{Key: "args", Value: yaml.MapSlice{{Key: "opt", Value: nil}}},
				},
				SbxenvKitEntry{
					Source: "base",
					Args:   yaml.MapSlice{{Key: "flag", Value: nil}},
				},
			},
		},
		Spec: NewMixin("nil-box"),
		App:  SandboxApp{Sandbox: "nil-box"},
	}
	ApplySbxenvToSandbox(sb)
	if got := sb.Spec.Env()["EMPTY"]; got != "" {
		t.Fatalf("nil env value = %q, want empty string", got)
	}
	if len(sb.App.Create.Kits) != 1 || sb.App.Create.Kits[0] != "base" {
		t.Fatalf("nil kit source should be skipped, got %v", sb.App.Create.Kits)
	}
	if len(sb.App.Create.KitArgs) != 1 || sb.App.Create.KitArgs[0] != "base.flag=" {
		t.Fatalf("nil kit arg value = %v, want [base.flag=]", sb.App.Create.KitArgs)
	}
}

func TestSbxenvSplitWorkspaceWindowsDrive(t *testing.T) {
	cases := []struct {
		in     string
		path   string
		target string
		ro     bool
	}{
		{`C:\src`, `C:\src`, "", false},
		{`C:\src:/workspace`, `C:\src`, "/workspace", false},
		{`C:\src:/workspace:ro`, `C:\src`, "/workspace", true},
		{`C:/src:/workspace`, `C:/src`, "/workspace", false},
		{`C:/src`, `C:/src`, "", false},
		{`c:\src:ro`, `c:\src`, "", true},
		{`/home/u/src:/workspace:ro`, `/home/u/src`, "/workspace", true},
		{`~:/workspace`, `~`, "/workspace", false},
	}
	for _, tc := range cases {
		p, tgt, ro := sbxenvSplitWorkspace(tc.in)
		if p != tc.path || tgt != tc.target || ro != tc.ro {
			t.Errorf("sbxenvSplitWorkspace(%q) = (%q, %q, %v), want (%q, %q, %v)",
				tc.in, p, tgt, ro, tc.path, tc.target, tc.ro)
		}
	}
}

func TestSbxenvCloneDeepCopiesNestedMapsAndSlices(t *testing.T) {
	innerMap := map[string]any{"a": "orig"}
	innerSlice := []any{innerMap}
	env := &Sbxenv{
		SchemaVersion: SbxenvSchemaVersion,
		Name:          "box",
		Agent:         "claude",
		Kits: []any{
			map[string]any{"source": "k", "args": map[string]any{"nested": innerSlice}},
		},
		Env: yaml.MapSlice{{Key: "K", Value: map[string]any{"x": "orig"}}},
	}
	cp := env.Clone()
	innerMap["a"] = "mutated"
	env.Env[0].Value.(map[string]any)["x"] = "mutated"

	gotKit := cp.Kits[0].(map[string]any)["args"].(map[string]any)["nested"].([]any)[0].(map[string]any)["a"]
	if gotKit != "orig" {
		t.Fatalf("Sbxenv.Clone aliased nested kit args: %v", gotKit)
	}
	gotEnv := cp.Env[0].Value.(map[string]any)["x"]
	if gotEnv != "orig" {
		t.Fatalf("Sbxenv.Clone aliased nested env map: %v", gotEnv)
	}
}
