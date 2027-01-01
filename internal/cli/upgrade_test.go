package cli

import (
	"bytes"
	"strings"
	"testing"
)

func executeCLI(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	cmd := New(&Options{}, func(*Options) error { return nil })
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return stdout.String(), stderr.String(), err
}

func TestUpgradeRejectsTooManyArgs(t *testing.T) {
	_, _, err := executeCLI(t, "upgrade", "latest", "unstable")
	if err == nil || !strings.Contains(err.Error(), "accepts at most 1 arg") {
		t.Fatalf("expected argument validation error, got %v", err)
	}
}
