package cli

import (
	"strings"
	"testing"
)

func TestUpgradeRejectsTooManyArgs(t *testing.T) {
	_, _, err := executeCLI(t, "upgrade", "latest", "unstable")
	if err == nil || !strings.Contains(err.Error(), "accepts at most 1 arg") {
		t.Fatalf("expected argument validation error, got %v", err)
	}
}
