package fleet

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fullSbxenvYAML = `# full environment
schemaVersion: "1"
name: full-box
args:
  model:
    description: Model to use
    default: ""
    pattern: '^[a-z0-9-]+$'
  token:
    description: Required token
    required: true
    enum: [alpha, beta]
agent: codex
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

func decodeFullSbxenv(t *testing.T) Sbxenv {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sbxenv.yaml")
	if err := os.WriteFile(path, []byte(fullSbxenvYAML), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	var env Sbxenv
	if err := readYAML(path, &env); err != nil {
		t.Fatalf("decode full sbxenv: %v", err)
	}
	return env
}

func TestSbxenvDecodesFullSchema(t *testing.T) {
	env := decodeFullSbxenv(t)
	if env.SchemaVersion != 1 || env.Name != "full-box" || env.Agent != "codex" {
		t.Fatalf("header = %+v", env)
	}
	if env.Workspace == nil || env.Workspace.Path != "." {
		t.Fatalf("workspace scalar shorthand not decoded: %+v", env.Workspace)
	}
	if env.Entrypoint == nil || len(*env.Entrypoint) != 2 {
		t.Fatalf("entrypoint = %v", env.Entrypoint)
	}
	if env.Cmd == nil || len(*env.Cmd) != 0 {
		t.Fatalf("explicit empty cmd not preserved: %v", env.Cmd)
	}
	if len(env.AdditionalWorkspaces) != 1 || !env.AdditionalWorkspaces[0].ReadOnly {
		t.Fatalf("additionalWorkspaces = %+v", env.AdditionalWorkspaces)
	}
	if env.Mounts["/host/data"] != "/var/lib/data" {
		t.Fatalf("mounts = %+v", env.Mounts)
	}
	if env.SandboxOptions == nil || env.SandboxOptions.Template != "ubuntu:24.04" || env.SandboxOptions.Display == nil || !*env.SandboxOptions.Display || env.SandboxOptions.GPU == nil || *env.SandboxOptions.GPU {
		t.Fatalf("sandboxOptions = %+v", env.SandboxOptions)
	}
	if len(env.Secrets) != 2 || env.Secrets["github"].Command != "gh auth token" || env.Secrets["openai"].Ref != "op://Vault/openai/key" {
		t.Fatalf("secrets = %+v", env.Secrets)
	}
	if env.Bindings["github"].APIKey == nil || len(env.Bindings["github"].APIKey.Domains) != 2 {
		t.Fatalf("bindings = %+v", env.Bindings)
	}
	if env.Registries["ghcr.io"].Secret == nil || env.Registries["ghcr.io"].Username == nil {
		t.Fatalf("registries = %+v", env.Registries)
	}
	if env.MCP == nil || len(env.MCP.Servers) != 2 || env.MCP.Servers[1].Command != "npx" {
		t.Fatalf("mcp = %+v", env.MCP)
	}
	if len(env.Ports) != 1 || env.Ports[0].HostIP != "127.0.0.1" || env.Ports[0].Protocol != "tcp4" {
		t.Fatalf("ports = %+v", env.Ports)
	}
	if env.Lifecycle == nil || len(env.Lifecycle.Initialize) != 1 || env.Lifecycle.PostCreate[0].Command != "echo ready" {
		t.Fatalf("lifecycle = %+v", env.Lifecycle)
	}
}

func TestSbxenvCloneCopiesFullSchema(t *testing.T) {
	env := decodeFullSbxenv(t)
	cp := env.Clone()
	env.Args["token"].Enum[0] = "changed"
	env.Bindings["github"].APIKey.Domains[0] = "changed"
	env.Secrets["github"] = SbxenvSecret{Value: "changed"}
	env.MCP.Servers[1].Args[0] = "changed"
	env.Lifecycle.Initialize[0].Command = "changed"
	if cp.Args["token"].Enum[0] != "alpha" {
		t.Fatalf("clone aliased arg enum: %+v", cp.Args["token"])
	}
	if cp.Bindings["github"].APIKey.Domains[0] != "api.github.com" {
		t.Fatalf("clone aliased binding domains: %+v", cp.Bindings)
	}
	if cp.Secrets["github"].Command != "gh auth token" {
		t.Fatalf("clone aliased secrets: %+v", cp.Secrets)
	}
	if cp.MCP.Servers[1].Args[0] != "-y" {
		t.Fatalf("clone aliased mcp args: %+v", cp.MCP.Servers[1])
	}
	if cp.Lifecycle.Initialize[0].Command != "./scripts/fetch.sh" {
		t.Fatalf("clone aliased lifecycle: %+v", cp.Lifecycle)
	}
}

func TestSandboxWritePreservesFullSbxenvFields(t *testing.T) {
	dir := t.TempDir()
	f, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	env := decodeFullSbxenv(t)
	saved, err := f.CreateSandboxFromSbxenv("full-box", &env, SandboxApp{Sandbox: "full-box"})
	if err != nil {
		t.Fatalf("CreateSandboxFromSbxenv: %v", err)
	}
	// Trigger a rewrite through the normal sidecar path.
	saved.App.RunArgs = "--extra"
	if err := f.SaveSandbox(saved); err != nil {
		t.Fatalf("SaveSandbox: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(saved.Dir, sbxenvFile))
	if err != nil {
		t.Fatalf("read sbxenv: %v", err)
	}
	for _, want := range []string{"args:", "entrypoint:", "mounts:", "sandboxOptions:", "secrets:", "bindings:", "registries:", "mcp:", "lifecycle:"} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("rewritten sbxenv lost %q:\n%s", want, raw)
		}
	}
	reloaded, err := Open(dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	got, ok := reloaded.Sandbox("full-box")
	if !ok || got.Sbxenv == nil {
		t.Fatal("full-box missing after reopen")
	}
	if got.Sbxenv.Secrets["github"].Command != "gh auth token" || got.Sbxenv.Lifecycle == nil {
		t.Fatalf("full schema fields not reloaded: %+v", got.Sbxenv)
	}
	if got.App.RunArgs != "--extra" {
		t.Fatalf("sidecar delta lost: %+v", got.App)
	}
}
