package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/JLugagne/sandwarden/internal/sbx"
)

func TestInspectWorkspaceSbxenvLoadsCreateFields(t *testing.T) {
	core := newExportApp(t)
	folder := t.TempDir()
	content := `schemaVersion: 1
name: web-dev
agent: claude
kits:
  - ./my-kit
  - source: docker.io/sbx/gh:1.0.0
    args:
      version: "2.0.0"
workspace:
  path: ./app
  clone: true
additionalWorkspaces:
  - path: /abs/other
    target: /src/other
env:
  NODE_ENV: development
ports:
  - sandbox: 3000
    host: 8080
    protocol: tcp
`
	if err := os.WriteFile(filepath.Join(folder, "sbxenv.yaml"), []byte(content), 0o644); err != nil {
		t.Fatalf("write sbxenv: %v", err)
	}

	probe, err := core.InspectWorkspaceSbxenv(folder)
	if err != nil {
		t.Fatalf("InspectWorkspaceSbxenv: %v", err)
	}
	if !probe.Exists || probe.Error != "" || probe.Values == nil {
		t.Fatalf("unexpected probe: %+v", probe)
	}
	values := probe.Values
	if values.Name != "web-dev" || values.Agent != "claude" || !values.Clone {
		t.Fatalf("unexpected identity: %+v", values)
	}
	wantWorkspaces := []WorkspaceSbxenvWorkspace{
		{Path: filepath.Join(folder, "app"), ReadOnly: false},
		{Path: "/abs/other", Target: "/src/other", ReadOnly: false},
	}
	if !slices.Equal(values.Workspaces, wantWorkspaces) {
		t.Fatalf("workspaces = %+v, want %+v", values.Workspaces, wantWorkspaces)
	}
	wantKits := []string{filepath.Join(folder, "my-kit"), "docker.io/sbx/gh:1.0.0"}
	if !slices.Equal(values.Kits, wantKits) {
		t.Fatalf("kits = %v, want %v", values.Kits, wantKits)
	}
	if !slices.Equal(values.KitArgs, []string{"gh.version=2.0.0"}) {
		t.Fatalf("kitArgs = %v", values.KitArgs)
	}
	if !slices.Equal(values.Env, []string{"NODE_ENV=development"}) {
		t.Fatalf("env = %v", values.Env)
	}
	if !slices.Equal(values.Publish, []string{"8080:3000/tcp"}) {
		t.Fatalf("publish = %v", values.Publish)
	}
}

func TestInspectWorkspaceSbxenvReportsMissingAndInvalidFiles(t *testing.T) {
	core := newExportApp(t)
	empty := t.TempDir()
	probe, err := core.InspectWorkspaceSbxenv(empty)
	if err != nil {
		t.Fatalf("missing inspect: %v", err)
	}
	if probe.Exists || probe.Values != nil {
		t.Fatalf("missing file probe = %+v", probe)
	}

	broken := t.TempDir()
	if err := os.WriteFile(filepath.Join(broken, "sbxenv.yaml"), []byte("schemaVersion: 1\nagent: claude\nunknown: nope\n"), 0o644); err != nil {
		t.Fatalf("write broken sbxenv: %v", err)
	}
	probe, err = core.InspectWorkspaceSbxenv(broken)
	if err != nil {
		t.Fatalf("broken inspect: %v", err)
	}
	if !probe.Exists || probe.Error == "" || probe.Values != nil {
		t.Fatalf("broken file probe = %+v", probe)
	}
}

func TestCreateSandboxWritesWorkspaceSbxenv(t *testing.T) {
	newSkillsStub(t)
	a, _ := newTestApp(t)
	workspace := t.TempDir()
	var out bytes.Buffer
	err := a.CreateSandbox(context.Background(), CreateRequest{Opts: sbx.CreateOptions{
		Name:       "box",
		Agent:      "claude",
		Workspaces: []string{workspace},
		Env:        []string{"NODE_ENV=development"},
	}}, &out)
	if err != nil {
		t.Fatalf("CreateSandbox: %v\n%s", err, out.String())
	}
	target := filepath.Join(workspace, "sbxenv.yaml")
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("workspace sbxenv.yaml not written: %v", err)
	}
	for _, want := range []string{
		"schemaVersion: 1",
		"name: box",
		"agent: claude",
		"path: " + workspace,
		"NODE_ENV: development",
	} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("sbxenv.yaml missing %q:\n%s", want, data)
		}
	}
	if !strings.Contains(out.String(), "workspace config: wrote "+target) {
		t.Fatalf("job output did not report the workspace config: %s", out.String())
	}
}

func TestCreateSandboxNeverReplacesExistingWorkspaceSbxenv(t *testing.T) {
	newSkillsStub(t)
	a, _ := newTestApp(t)
	workspace := t.TempDir()
	target := filepath.Join(workspace, "sbxenv.yaml")
	existing := []byte("# hand-written\nschemaVersion: 1\nagent: shell\n")
	if err := os.WriteFile(target, existing, 0o644); err != nil {
		t.Fatalf("seed sbxenv: %v", err)
	}
	var out bytes.Buffer
	err := a.CreateSandbox(context.Background(), CreateRequest{Opts: sbx.CreateOptions{
		Name:       "box",
		Agent:      "claude",
		Workspaces: []string{workspace},
	}}, &out)
	if err != nil {
		t.Fatalf("CreateSandbox: %v\n%s", err, out.String())
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read sbxenv: %v", err)
	}
	if !bytes.Equal(data, existing) {
		t.Fatalf("existing workspace sbxenv.yaml was replaced:\n%s", data)
	}
	if !strings.Contains(out.String(), "already exists; left untouched") {
		t.Fatalf("job output did not mention the existing file: %s", out.String())
	}
}
