package sbx

import (
	"context"
	"testing"
)

func TestListSkillsArray(t *testing.T) {
	logPath := newStubSbx(t, `[{"name":"frontend-design","description":"UI skill","source":"anthropics/skills"}]`)
	skills, err := New("/nonexistent.sock").ListSkills(context.Background())
	if err != nil {
		t.Fatalf("ListSkills: %v", err)
	}
	if len(skills) != 1 || skills[0].Name != "frontend-design" || skills[0].Source != "anthropics/skills" {
		t.Fatalf("unexpected skills: %+v", skills)
	}
	calls := stubCalls(t, logPath)
	if len(calls) != 1 || calls[0] != "skills ls --json" {
		t.Fatalf("unexpected calls: %v", calls)
	}
}

func TestListSkillsWrapped(t *testing.T) {
	newStubSbx(t, `{"skills":[{"name":"pdf"}]}`)
	skills, err := New("/nonexistent.sock").ListSkills(context.Background())
	if err != nil {
		t.Fatalf("ListSkills: %v", err)
	}
	if len(skills) != 1 || skills[0].Name != "pdf" {
		t.Fatalf("unexpected skills: %+v", skills)
	}
}

func TestSkillsMutations(t *testing.T) {
	logPath := newStubSbx(t, "")
	client := New("/nonexistent.sock")
	ctx := context.Background()

	if err := client.AddSkills(ctx, "anthropics/skills", []string{"pdf", "deploy"}, true); err != nil {
		t.Fatalf("AddSkills: %v", err)
	}
	if _, err := client.ImportSkills(ctx, true, false); err != nil {
		t.Fatalf("ImportSkills: %v", err)
	}
	if err := client.UpdateSkills(ctx, "pdf"); err != nil {
		t.Fatalf("UpdateSkills: %v", err)
	}
	if err := client.RemoveSkills(ctx, "deploy"); err != nil {
		t.Fatalf("RemoveSkills: %v", err)
	}

	want := []string{
		"skills add --force --skill pdf --skill deploy -- anthropics/skills",
		"skills import --dry-run",
		"skills update -- pdf",
		"skills rm -- deploy",
	}
	got := stubCalls(t, logPath)
	if len(got) != len(want) {
		t.Fatalf("expected %d calls, got %v", len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("call %d: want %q, got %q", i, want[i], got[i])
		}
	}
}

func TestSkillsValidation(t *testing.T) {
	client := New("/nonexistent.sock")
	ctx := context.Background()
	if err := client.AddSkills(ctx, "  ", nil, false); err == nil {
		t.Fatal("expected error for empty repo")
	}
	if err := client.RemoveSkills(ctx); err == nil {
		t.Fatal("expected error for empty names")
	}
}
