package kits

import (
	"os"
	"path/filepath"
	"testing"
)

func writeSpec(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "spec.yaml"), []byte("schemaVersion: \"2\"\nkind: mixin\nname: x\n"), 0o644); err != nil {
		t.Fatalf("write spec: %v", err)
	}
}

func TestDiscoverFindsTopLevelAndNestedKits(t *testing.T) {
	root := t.TempDir()
	writeSpec(t, filepath.Join(root, "code-server"))
	writeSpec(t, filepath.Join(root, "nested", "deep", "my-kit"))
	writeSpec(t, filepath.Join(root, "spec"))
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatalf("mkdir docs: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("hi"), 0o644); err != nil {
		t.Fatalf("write readme: %v", err)
	}

	found, err := Discover(root)
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	if len(found) != 3 {
		t.Fatalf("expected 3 kits, got %+v", found)
	}
	got := map[string]string{}
	for _, candidate := range found {
		got[candidate.RelPath] = candidate.Name
	}
	for _, want := range []string{"code-server", "nested/deep/my-kit", "spec"} {
		if _, ok := got[want]; !ok {
			t.Fatalf("missing %q in %+v", want, got)
		}
	}
}

func TestDiscoverSkipsVCSAndDependencies(t *testing.T) {
	root := t.TempDir()
	writeSpec(t, filepath.Join(root, ".git", "hidden-kit"))
	writeSpec(t, filepath.Join(root, "node_modules", "dep-kit"))
	writeSpec(t, filepath.Join(root, "real-kit"))

	found, err := Discover(root)
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	if len(found) != 1 || found[0].RelPath != "real-kit" {
		t.Fatalf("expected only real-kit, got %+v", found)
	}
}

func TestDiscoverDoesNotNestKitsInsideKits(t *testing.T) {
	root := t.TempDir()
	kit := filepath.Join(root, "outer")
	writeSpec(t, kit)
	writeSpec(t, filepath.Join(kit, "files", "inner"))

	found, err := Discover(root)
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	if len(found) != 1 || found[0].RelPath != "outer" {
		t.Fatalf("expected only outer, got %+v", found)
	}
}

func writeV3Descriptor(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	content := "# syntax=docker/sandbox-kit:3\nschemaVersion: \"3\"\nkind: mixin\ndisplayName: x\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write descriptor: %v", err)
	}
}

func TestDiscoverFindsV2AndV3Kits(t *testing.T) {
	root := t.TempDir()
	writeSpec(t, filepath.Join(root, "v2-kit"))
	writeV3Descriptor(t, filepath.Join(root, "neovim", "neovim.yaml"))
	writeV3Descriptor(t, filepath.Join(root, "neovim", "legacy", "old.yaml"))
	writeV3Descriptor(t, filepath.Join(root, "testdata", "ignored", "ignored.yaml"))

	comment := filepath.Join(root, "comment-kit", "comment-kit.dockerfile")
	if err := os.MkdirAll(filepath.Dir(comment), 0o755); err != nil {
		t.Fatalf("mkdir comment kit: %v", err)
	}
	commentBody := "# syntax=docker/sandbox-kit:3\n# kit:\n#   schemaVersion: \"3\"\n#   kind: mixin\n# syntax=docker/dockerfile:1\nFROM scratch\n"
	if err := os.WriteFile(comment, []byte(commentBody), 0o644); err != nil {
		t.Fatalf("write comment descriptor: %v", err)
	}

	found, err := Discover(root)
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	if len(found) != 3 {
		t.Fatalf("expected 3 kits, got %+v", found)
	}
	byPath := map[string]Candidate{}
	for _, candidate := range found {
		byPath[candidate.RelPath] = candidate
	}
	v2, ok := byPath["v2-kit"]
	if !ok || v2.SchemaVersion != "2" || v2.Descriptor != "v2-kit/spec.yaml" {
		t.Fatalf("unexpected v2 candidate: %+v", v2)
	}
	v3, ok := byPath["neovim"]
	if !ok || v3.SchemaVersion != "3" || v3.Descriptor != "neovim/neovim.yaml" || v3.Name != "neovim" {
		t.Fatalf("unexpected v3 candidate: %+v", v3)
	}
	commentCandidate, ok := byPath["comment-kit"]
	if !ok || commentCandidate.SchemaVersion != "3" || commentCandidate.Descriptor != "comment-kit/comment-kit.dockerfile" {
		t.Fatalf("unexpected comment descriptor candidate: %+v", commentCandidate)
	}
}

func TestReadDescriptorExtractsCommentBlock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kit.dockerfile")
	body := "# syntax=docker/sandbox-kit:3\n# kit:\n#   schemaVersion: \"3\"\n#   kind: mixin\n#   displayName: Demo\n# syntax=docker/dockerfile:1\nFROM scratch\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write dockerfile: %v", err)
	}
	data, err := ReadDescriptor(path)
	if err != nil {
		t.Fatalf("read descriptor: %v", err)
	}
	want := "schemaVersion: \"3\"\nkind: mixin\ndisplayName: Demo\n"
	if string(data) != want {
		t.Fatalf("descriptor = %q, want %q", data, want)
	}
}
