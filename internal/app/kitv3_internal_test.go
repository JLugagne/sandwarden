package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/JLugagne/sandwarden/internal/fleet"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
)

func initKitRepo(t *testing.T, dir string) {
	t.Helper()
	repo, err := git.PlainInit(dir, false)
	if err != nil {
		t.Fatalf("init repo: %v", err)
	}
	worktree, err := repo.Worktree()
	if err != nil {
		t.Fatalf("worktree: %v", err)
	}
	if _, err := worktree.Add("."); err != nil {
		t.Fatalf("add: %v", err)
	}
	if _, err := worktree.Commit("seed", &git.CommitOptions{
		Author: &object.Signature{Name: "Test", Email: "test@example.com", When: time.Now()},
	}); err != nil {
		t.Fatalf("commit: %v", err)
	}
}

func v3DescriptorFixture() string {
	return `# syntax=docker/sandbox-kit:3
schemaVersion: "3"
displayName: Neovim
description: Installs Neovim ${{ kit.args.version }}
sourceUrl: https://github.com/neovim/neovim
kind: mixin
version: "${{ kit.args.version }}"
provides: ["neovim@${{ kit.args.version }}"]
args:
  version:
    default: "0.12.5"
    pattern: '^[0-9]+\.[0-9]+\.[0-9]+$'
    description: Neovim release to install
    buildArg: NVIM_VERSION
  repo:
    required: true
    description: Repository to clone
capabilities:
  - type: com.docker.sandbox/network-policy@2
    config:
      install:
        allow: [github.com, objects.githubusercontent.com]
      runtime:
        allow:
          - github.com
          - hosts: [api.github.com]
            methods: [GET]
        deny: [telemetry.example.com]
  - type: com.docker.sandbox/lifecycle@1
    config:
      install:
        - command: "echo installing"
          user: "0"
          description: Install things
      startup:
        - command: [sh, -c, "echo boot"]
      files:
        - path: /home/agent/.config/kit.json
          content: '{"version": "${{ kit.args.version }}"}'
          mode: "0644"
  - type: com.docker.sandbox/port@1
    config:
      name: dev
      container: 8080
      transport: tcp
  - group:
      name: extra
      capabilities:
        - type: com.docker.sandbox/port@1
          config:
            container: 9090
            transport: udp
`
}

func TestParseKitSpecV3(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "neovim")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "neovim.yaml"), []byte(v3DescriptorFixture()), 0o644); err != nil {
		t.Fatalf("write descriptor: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "neovim.dockerfile"), []byte("# syntax=docker/dockerfile:1\nFROM scratch\n"), 0o644); err != nil {
		t.Fatalf("write dockerfile: %v", err)
	}

	spec, err := parseKitSpec(dir)
	if err != nil {
		t.Fatalf("parseKitSpec: %v", err)
	}
	if spec.SchemaVersion != "3" || spec.Kind != "mixin" || spec.Name != "neovim" {
		t.Fatalf("unexpected identity: %+v", spec)
	}
	if spec.DisplayName != "Neovim" || spec.Version != "0.12.5" || spec.Description != "Installs Neovim 0.12.5" {
		t.Fatalf("unexpected metadata: %+v", spec)
	}
	if spec.SourceURL != "https://github.com/neovim/neovim" {
		t.Fatalf("sourceURL = %q", spec.SourceURL)
	}
	if len(spec.Arguments) != 2 || spec.Arguments["version"].Default == nil || *spec.Arguments["version"].Default != "0.12.5" {
		t.Fatalf("arguments = %+v", spec.Arguments)
	}
	if !spec.Arguments["repo"].Required {
		t.Fatalf("repo arg should be required: %+v", spec.Arguments["repo"])
	}
	if got := spec.Permissions.Network.Allow; len(got) != 3 {
		t.Fatalf("network allow = %v, want 3 hosts", got)
	}
	if got := spec.Permissions.Network.Deny; len(got) != 1 || got[0] != "telemetry.example.com" {
		t.Fatalf("network deny = %v", got)
	}
	if len(spec.Ports) != 2 || spec.Ports[0].Container != 8080 || spec.Ports[0].Name != "dev" || spec.Ports[1].Container != 9090 {
		t.Fatalf("ports = %+v", spec.Ports)
	}
	if len(spec.Setup.Install) != 1 || spec.Setup.Install[0].Command != "echo installing" || spec.Setup.Install[0].User != "0" {
		t.Fatalf("setup install = %+v", spec.Setup.Install)
	}
	if len(spec.Setup.Startup) != 1 || spec.Setup.Startup[0].Command != "sh -c echo boot" {
		t.Fatalf("setup startup = %+v", spec.Setup.Startup)
	}
	if len(spec.Setup.Files) != 1 || spec.Setup.Files[0].Path != "/home/agent/.config/kit.json" {
		t.Fatalf("setup files = %+v", spec.Setup.Files)
	}
}

func TestSyncKitStoreDiscoversV3WithoutSbxInspect(t *testing.T) {
	ctx := context.Background()
	a, _ := newTestApp(t)
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	// A stable sbx that cannot read v3 artifacts must not prevent cataloging:
	// v3 descriptors are parsed locally.
	bin := filepath.Join(t.TempDir(), "sbx")
	script := `#!/bin/sh
if [ "$1" = "kit" ] && [ "$2" = "inspect" ]; then
  printf '%s\n' 'ERROR: unrecognized kit artifact' >&2
  exit 1
fi
exit 0
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake sbx: %v", err)
	}
	t.Setenv("SBX_BINARY", bin)

	src := t.TempDir()
	kitDir := filepath.Join(src, "neovim")
	if err := os.MkdirAll(kitDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(kitDir, "neovim.yaml"), []byte(v3DescriptorFixture()), 0o644); err != nil {
		t.Fatalf("write descriptor: %v", err)
	}
	initKitRepo(t, src)

	reg, err := a.Fleet.CreateStore(fleet.StoreReg{Kind: fleet.StoreKits, Name: "contrib", URL: "file://" + src})
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	if _, err := a.syncKitStore(ctx, reg); err != nil {
		t.Fatalf("sync: %v", err)
	}
	items, err := a.Store.ListKitItems(ctx, reg.Slug)
	if err != nil {
		t.Fatalf("list kit items: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 kit, got %+v", items)
	}
	item := items[0]
	if item.Name != "neovim" || item.Kind != "mixin" || item.DisplayName != "Neovim" || item.Version != "0.12.5" {
		t.Fatalf("unexpected catalog item: %+v", item)
	}
	if item.RelPath != "neovim" || item.Description != "Installs Neovim 0.12.5" {
		t.Fatalf("unexpected catalog path/description: %+v", item)
	}
	states, err := a.Store.StoreStates(ctx, string(fleet.StoreKits))
	if err != nil {
		t.Fatalf("store states: %v", err)
	}
	if states[reg.Slug].SyncedAt == "" || states[reg.Slug].Error != "" {
		t.Fatalf("v3 sync state = %+v", states[reg.Slug])
	}
}
