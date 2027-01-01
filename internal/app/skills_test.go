package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func newNativeSkillsStub(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	logPath := filepath.Join(dir, "calls.log")
	bin := filepath.Join(dir, "sbx")
	script := "#!/bin/sh\n" +
		"echo \"$*\" >> " + logPath + "\n" +
		"if [ \"$1\" = \"skills\" ] && [ \"$2\" = \"ls\" ]; then\n" +
		"  printf '%s\\n' '[{\"name\":\"pdf\",\"description\":\"Read PDFs\",\"source\":\"acme/skills\",\"path\":\"/skills/pdf\"}]'\n" +
		"  exit 0\n" +
		"fi\n" +
		"if [ \"$1\" = \"skills\" ] && [ \"$2\" = \"import\" ]; then\n" +
		"  printf '%s\\n' 'imported 1 skill'\n" +
		"  exit 0\n" +
		"fi\n" +
		"exit 0\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("write stub: %v", err)
	}
	t.Setenv("SBX_BINARY", bin)
	return logPath
}

func TestNativeSkillsWrapper(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, _ := newTestApp(t)
	logPath := newNativeSkillsStub(t)

	events, unsubscribe := a.Hub.Subscribe()
	defer unsubscribe()

	skills, err := a.ListSkills(ctx)
	if err != nil {
		t.Fatalf("ListSkills: %v", err)
	}
	if len(skills) != 1 || skills[0].Name != "pdf" || skills[0].Source != "acme/skills" {
		t.Fatalf("ListSkills = %+v", skills)
	}

	if err := a.AddSkills(ctx, "acme/skills", []string{"pdf"}, true); err != nil {
		t.Fatalf("AddSkills: %v", err)
	}
	waitForTopic(t, events, TopicSkills)

	out, err := a.ImportSkills(ctx, true, false)
	if err != nil {
		t.Fatalf("ImportSkills dry-run: %v", err)
	}
	if out == "" {
		t.Fatal("ImportSkills returned empty output")
	}

	if err := a.UpdateSkills(ctx, "pdf"); err != nil {
		t.Fatalf("UpdateSkills: %v", err)
	}
	waitForTopic(t, events, TopicSkills)

	if err := a.RemoveSkills(ctx, "pdf"); err != nil {
		t.Fatalf("RemoveSkills: %v", err)
	}
	waitForTopic(t, events, TopicSkills)

	calls := skillCalls(t, logPath)
	want := []string{
		"skills ls --json",
		"skills add --force --skill pdf -- acme/skills",
		"skills ls --json",
		"skills import --dry-run",
		"skills update -- pdf",
		"skills ls --json",
		"skills rm -- pdf",
		"skills ls --json",
	}
	if !slices.Equal(calls, want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
}
