package app

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/JLugagne/sandwarden/internal/sbx"
)

const editorFullYAML = `schemaVersion: "1"
name: full-box
agent: codex
args:
  model:
    description: Model
    default: gpt-6
    pattern: '^[a-z0-9-]+$'
  token:
    required: true
    enum: [alpha, beta]
entrypoint: ["/bin/sh", "-lc"]
cmd: []
kits:
  - sbx/codex:1.2.3
  - source: docker/sbx-kit-gh:2.0.0
    args:
      version: "2.1.0"
workspace: .
additionalWorkspaces:
  - path: ./docs
    target: /docs
    readOnly: true
mounts:
  /host/data: /var/lib/data
env:
  ZED: last
  ALPHA: first
sandboxOptions:
  template: ubuntu:24.04
  memory: 8g
  cpus: 4
  rootSize: 40g
  dockerSize: 20g
  clonedWorkspaceSize: 10g
  pullPolicy: always
  skills: readonly
  display: true
  gpu: false
  fuse: false
  nested: true
  usb: ["0x1234:0x5678"]
  writableEnvFiles: false
secrets:
  github:
    command: gh auth token
    refresh: 55m
    backend: cli
    noVerify: true
  openai:
    ref: op://Vault/openai/key
    snapshot: true
bindings:
  github:
    apiKey:
      domains: [api.github.com, github.com]
  openai:
    oauth:
      domains: [auth.openai.com]
registries:
  ghcr.io:
    secret:
      command: gh auth token
    username:
      ref: op://Vault/registry/user
mcp:
  servers:
    - name: docs
      url: https://mcp.example.com
    - name: local
      command: npx
      args: ["-y", "some-mcp"]
ports:
  - sandbox: 8080
    host: 18080
    protocol: tcp4
    hostIP: 127.0.0.1
lifecycle:
  initialize:
    - name: fixtures
      command: ./scripts/fetch.sh
      workdir: .
      timeout: 5m
  postCreate:
    - command: echo ready
  preRemove:
    - command: rm -rf .tmp
`

func TestOpenAndSaveSbxenvRoundTripFullSchema(t *testing.T) {
	core := newExportApp(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "sbxenv.yaml")
	if err := os.WriteFile(path, []byte(editorFullYAML), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	view, err := core.OpenSbxenvFile(path)
	if err != nil {
		t.Fatalf("OpenSbxenvFile: %v", err)
	}
	if !view.Exists || view.Path != path || view.Folder != dir {
		t.Fatalf("view = %+v", view)
	}
	doc := view.Document
	if doc.SchemaVersion != 1 || doc.Name != "full-box" || doc.Agent != "codex" {
		t.Fatalf("document header = %+v", doc)
	}
	if doc.Workspace == nil || doc.Workspace.Path != "." || len(doc.AdditionalWorkspaces) != 1 || !doc.AdditionalWorkspaces[0].ReadOnly {
		t.Fatalf("workspaces = %+v / %+v", doc.Workspace, doc.AdditionalWorkspaces)
	}
	if !doc.EntrypointPresent || len(doc.Entrypoint) != 2 || !doc.CmdPresent || len(doc.Cmd) != 0 {
		t.Fatalf("entrypoint/cmd = %+v / %+v", doc.Entrypoint, doc.Cmd)
	}
	if len(doc.Kits) != 2 || doc.Kits[1].Source != "docker/sbx-kit-gh:2.0.0" || len(doc.Kits[1].Args) != 1 {
		t.Fatalf("kits = %+v", doc.Kits)
	}
	if len(doc.Args) != 2 || doc.Args[1].Name != "token" || !doc.Args[1].Required || !slices.Equal(doc.Args[1].Enum, []string{"alpha", "beta"}) {
		t.Fatalf("args = %+v", doc.Args)
	}
	if len(doc.Mounts) != 1 || doc.Mounts[0].Target != "/host/data" || doc.Mounts[0].HostPath != "/var/lib/data" {
		t.Fatalf("mounts = %+v", doc.Mounts)
	}
	if doc.SandboxOptions == nil || doc.SandboxOptions.Template != "ubuntu:24.04" || doc.SandboxOptions.Display == nil || !*doc.SandboxOptions.Display || doc.SandboxOptions.GPU == nil || *doc.SandboxOptions.GPU {
		t.Fatalf("sandboxOptions = %+v", doc.SandboxOptions)
	}
	if len(doc.Secrets) != 2 || doc.Secrets[0].Service != "github" || doc.Secrets[0].Command != "gh auth token" || doc.Secrets[1].Ref != "op://Vault/openai/key" {
		t.Fatalf("secrets = %+v", doc.Secrets)
	}
	if len(doc.Bindings) != 2 || doc.Bindings[0].Service != "github" || !slices.Equal(doc.Bindings[0].APIKeyDomains, []string{"api.github.com", "github.com"}) {
		t.Fatalf("bindings = %+v", doc.Bindings)
	}
	if len(doc.Registries) != 1 || doc.Registries[0].Host != "ghcr.io" || doc.Registries[0].Username == nil {
		t.Fatalf("registries = %+v", doc.Registries)
	}
	if doc.MCP == nil || len(doc.MCP.Servers) != 2 || doc.MCP.Servers[1].Args[0] != "-y" {
		t.Fatalf("mcp = %+v", doc.MCP)
	}
	if len(doc.Ports) != 1 || doc.Ports[0].HostIP != "127.0.0.1" || doc.Ports[0].Host != 18080 {
		t.Fatalf("ports = %+v", doc.Ports)
	}
	if doc.Lifecycle == nil || len(doc.Lifecycle.Initialize) != 1 || doc.Lifecycle.Initialize[0].Timeout != "5m" || len(doc.Lifecycle.PostCreate) != 1 {
		t.Fatalf("lifecycle = %+v", doc.Lifecycle)
	}

	// Edit a few fields across sections and save back.
	doc.Name = "renamed-box"
	doc.Env = append(doc.Env, SbxenvKV{Key: "NEW", Value: "value"})
	doc.Ports[0].Host = 19000
	doc.Secrets[0].Refresh = "10m"
	doc.Lifecycle.PreRemove = append(doc.Lifecycle.PreRemove, SbxenvLifecycleCommandForm{Command: "echo bye"})

	saved, err := core.SaveSbxenvFile(path, doc)
	if err != nil {
		t.Fatalf("SaveSbxenvFile: %v", err)
	}
	if !saved.Exists || saved.Path != path {
		t.Fatalf("saved view = %+v", saved)
	}
	reopened, err := core.OpenSbxenvFile(path)
	if err != nil {
		t.Fatalf("reopen saved: %v", err)
	}
	got := reopened.Document
	if got.Name != "renamed-box" || got.Ports[0].Host != 19000 || got.Secrets[0].Refresh != "10m" {
		t.Fatalf("edits did not round-trip: %+v", got)
	}
	if got.CmdPresent == false || len(got.Cmd) != 0 {
		t.Fatalf("explicit empty cmd was not preserved: %+v", got.Cmd)
	}
	if len(got.Env) != 3 || got.Env[2].Key != "NEW" {
		t.Fatalf("env not preserved: %+v", got.Env)
	}
}

func TestSbxenvSecretFormJSONIsFlat(t *testing.T) {
	data, err := json.Marshal(SbxenvSecretForm{
		Service:                "github",
		SbxenvSecretSourceForm: SbxenvSecretSourceForm{Command: "gh auth token", Refresh: "55m"},
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var row map[string]any
	if err := json.Unmarshal(data, &row); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, key := range []string{"service", "command", "refresh"} {
		if _, ok := row[key]; !ok {
			t.Fatalf("JSON missing top-level %q: %s", key, data)
		}
	}
	var decoded SbxenvSecretForm
	if err := json.Unmarshal([]byte(`{"service":"github","ref":"op://Vault/key","noVerify":true}`), &decoded); err != nil {
		t.Fatalf("decode flat JSON: %v", err)
	}
	if decoded.Service != "github" || decoded.Ref != "op://Vault/key" || !decoded.NoVerify {
		t.Fatalf("flat JSON did not decode: %+v", decoded)
	}
}

func TestPatchSbxenvYAMLPreservesUserFormattingAndOnlyEditsTouchedKeys(t *testing.T) {
	core := newExportApp(t)
	raw := `# user header
schemaVersion: "1"
name: "keep-box" # inline name comment
agent: 'claude'
env:
  A: "hello" # keep env comment
  B: 'single'
workspace: ./app
ports:
  - sandbox: 8080 # keep port comment
    host: 18080
`
	// Build the form from the raw YAML directly.
	doc, err := core.ParseSbxenvYAML(raw)
	if err != nil {
		t.Fatalf("ParseSbxenvYAML: %v", err)
	}
	doc.Name = "renamed"
	doc.Env = append(doc.Env, SbxenvKV{Key: "C", Value: "new"})
	doc.SandboxOptions = &SbxenvSandboxOptionsForm{
		Template: "", Memory: "8g", CPUs: 0, RootSize: "", DockerSize: "",
		ClonedWorkspaceSize: "", PullPolicy: "", Skills: "", USB: []string{},
	}
	patched, err := core.PatchSbxenvYAML(raw, doc)
	if err != nil {
		t.Fatalf("PatchSbxenvYAML: %v", err)
	}
	for _, want := range []string{
		"# user header",
		`schemaVersion: "1"`,
		`agent: 'claude'`,
		`A: "hello" # keep env comment`,
		`B: 'single'`,
		`workspace: ./app`,
		`sandbox: 8080 # keep port comment`,
		`# inline name comment`,
		`name: "renamed"`,
		`C: new`,
		`sandboxOptions:`,
		`memory: 8g`,
	} {
		if !strings.Contains(patched, want) {
			t.Fatalf("patched YAML lost %q:\n%s", want, patched)
		}
	}
	// Untouched sections must stay in their original order and style.
	if strings.Index(patched, "agent: 'claude'") > strings.Index(patched, "env:") {
		t.Fatalf("agent moved or env rewritten unexpectedly:\n%s", patched)
	}

	// Removing an option deletes only that key.
	doc.Workspace = nil
	removed, err := core.PatchSbxenvYAML(patched, doc)
	if err != nil {
		t.Fatalf("Patch remove: %v", err)
	}
	if strings.Contains(removed, "workspace:") {
		t.Fatalf("removed workspace key still present:\n%s", removed)
	}
	if !strings.Contains(removed, `agent: 'claude'`) || !strings.Contains(removed, "# keep env comment") {
		t.Fatalf("removing workspace rewrote unrelated content:\n%s", removed)
	}
}

func TestPatchSbxenvYAMLGeneratesFullDocumentWhenEmpty(t *testing.T) {
	core := newExportApp(t)
	form := defaultSbxenvForm()
	form.Name = "generated-box"
	form.Env = []SbxenvKV{{Key: "NODE_ENV", Value: "development"}}
	form.Kits = []SbxenvKitForm{{Source: "sbx/codex:1.2.3", Args: []SbxenvArgValue{{Name: "model", Value: "gpt-6"}}}}
	out, err := core.PatchSbxenvYAML("", form)
	if err != nil {
		t.Fatalf("Patch empty: %v", err)
	}
	for _, want := range []string{"schemaVersion:", "name: generated-box", "agent: claude", "kits:", "sbx/codex:1.2.3", "NODE_ENV: development"} {
		if !strings.Contains(out, want) {
			t.Fatalf("generated YAML missing %q:\n%s", want, out)
		}
	}
}

func TestSaveSbxenvRawValidatesAndWritesVerbatim(t *testing.T) {
	core := newExportApp(t)
	path := filepath.Join(t.TempDir(), "sbxenv.yaml")
	raw := "# manually edited\nschemaVersion: \"1\"\nname: raw-box\nagent: 'claude'\nenv:\n  A: \"value\"\n"
	saved, err := core.SaveSbxenvRaw(path, raw)
	if err != nil {
		t.Fatalf("SaveSbxenvRaw: %v", err)
	}
	if saved.Raw != raw || saved.Document.Name != "raw-box" || saved.Document.Agent != "claude" {
		t.Fatalf("saved view = %+v", saved)
	}
	onDisk, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read raw: %v", err)
	}
	if string(onDisk) != raw {
		t.Fatalf("raw file changed:\n%s", onDisk)
	}
	if _, err := core.SaveSbxenvRaw(path, "schemaVersion: 1\nagent: claude\nunknown: nope\n"); err == nil {
		t.Fatal("SaveSbxenvRaw accepted invalid YAML")
	}
	if _, err := core.ParseSbxenvYAML("schemaVersion: 1\nagent: claude\nsecrets:\n  x:\n    ref: a\n    command: b\n"); err == nil {
		t.Fatal("ParseSbxenvYAML accepted a secret with both ref and command")
	}
}

func TestOpenSbxenvFolderResolvesSbxenvFileAndMissingStartsDefault(t *testing.T) {
	core := newExportApp(t)
	dir := t.TempDir()
	view, err := core.OpenSbxenvFile(dir)
	if err != nil {
		t.Fatalf("open missing folder sbxenv: %v", err)
	}
	if view.Exists || view.Path != filepath.Join(dir, "sbxenv.yaml") || view.Document.Agent != "claude" || view.Document.SchemaVersion != 1 {
		t.Fatalf("missing folder view = %+v", view)
	}
}

func TestSaveSbxenvFileValidatesSchema(t *testing.T) {
	core := newExportApp(t)
	path := filepath.Join(t.TempDir(), "sbxenv.yaml")
	valid := defaultSbxenvForm()
	cases := []struct {
		name   string
		mutate func(*SbxenvForm)
		want   string
	}{
		{"empty agent", func(f *SbxenvForm) { f.Agent = "" }, "agent is required"},
		{"bad schema", func(f *SbxenvForm) { f.SchemaVersion = 2 }, "unsupported schemaVersion"},
		{"blank workspace", func(f *SbxenvForm) { f.Workspace = &SbxenvWorkspaceForm{Path: ""} }, "workspace.path"},
		{"additional without workspace", func(f *SbxenvForm) {
			f.Workspace = nil
			f.AdditionalWorkspaces = []SbxenvAdditionalWorkspaceForm{{Path: "/x"}}
		}, "requires workspace"},
		{"secret sources", func(f *SbxenvForm) { f.Secrets = []SbxenvSecretForm{{Service: "github"}} }, "exactly one of ref, command or value"},
		{"secret double source", func(f *SbxenvForm) {
			f.Secrets = []SbxenvSecretForm{{Service: "github", SbxenvSecretSourceForm: SbxenvSecretSourceForm{Ref: "op://x", Command: "echo x"}}}
		}, "exactly one of ref, command or value"},
		{"mcp both", func(f *SbxenvForm) {
			f.MCP = &SbxenvMCPForm{Servers: []SbxenvMCPServerForm{{Name: "x", URL: "https://x", Command: "x"}}}
		}, "exactly one of url or command"},
		{"port range", func(f *SbxenvForm) { f.Ports = []SbxenvPortForm{{Sandbox: 70000}} }, "out of range"},
		{"args enum+pattern", func(f *SbxenvForm) {
			f.Args = []SbxenvArgForm{{Name: "x", Pattern: "^a$", Enum: []string{"a"}}}
		}, "pattern and enum are mutually exclusive"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			form := valid
			form.Workspace = &SbxenvWorkspaceForm{Path: "."}
			form.Args = []SbxenvArgForm{}
			form.AdditionalWorkspaces = nil
			form.Secrets = nil
			form.MCP = &SbxenvMCPForm{Servers: []SbxenvMCPServerForm{}}
			form.Ports = nil
			tc.mutate(&form)
			if _, err := core.SaveSbxenvFile(path, form); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("SaveSbxenvFile error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestValidateSbxenvInvokesEnvPlan(t *testing.T) {
	core := newExportApp(t)
	bin := filepath.Join(t.TempDir(), "sbx")
	script := "#!/bin/sh\nif [ \"$1\" = env ] && [ \"$2\" = plan ]; then printf 'ENV PLAN OK\\n'; exit 0; fi\nexit 1\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("write sbx stub: %v", err)
	}
	t.Setenv("SBX_BINARY", bin)
	core.Sbx = sbx.New("/nonexistent.sock")
	path := filepath.Join(t.TempDir(), "sbxenv.yaml")
	result, err := core.ValidateSbxenv(context.Background(), path)
	if err != nil {
		t.Fatalf("ValidateSbxenv: %v", err)
	}
	if !result.OK || !strings.Contains(result.Output, "ENV PLAN OK") {
		t.Fatalf("validation = %+v", result)
	}
}

func TestCreateSandboxFromSbxenvRunsEnvCreateAndRecordsFullConfig(t *testing.T) {
	ctx := context.Background()
	a, _ := newTestApp(t, "full-box")
	logPath := newSkillsStub(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "sbxenv.yaml")
	if err := os.WriteFile(path, []byte(editorFullYAML), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	var out bytes.Buffer
	if err := a.CreateSandboxFromSbxenv(ctx, path, []string{"token=alpha"}, &out); err != nil {
		t.Fatalf("CreateSandboxFromSbxenv: %v\n%s", err, out.String())
	}
	calls := skillCalls(t, logPath)
	if !slices.Contains(calls, "env create --env-arg token=alpha -- "+path) {
		t.Fatalf("sbx env create not invoked correctly: %v", calls)
	}
	saved, ok := a.Fleet.SandboxByName("full-box")
	if !ok {
		t.Fatal("sandbox config was not recorded")
	}
	raw, err := os.ReadFile(filepath.Join(saved.Dir, "sbxenv.yaml"))
	if err != nil {
		t.Fatalf("read saved sbxenv: %v", err)
	}
	for _, want := range []string{"secrets:", "bindings:", "registries:", "mcp:", "lifecycle:", "sandboxOptions:"} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("saved config lost %q:\n%s", want, raw)
		}
	}
	if !strings.Contains(out.String(), "config: saved") {
		t.Fatalf("job output missing config line: %s", out.String())
	}
}
