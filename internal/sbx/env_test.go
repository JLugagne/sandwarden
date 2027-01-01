package sbx

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newEnvSbxStub(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	logPath := filepath.Join(dir, "args.log")
	script := "#!/bin/sh\n" +
		"printf '%s\\n' \"$*\" >> \"$SBX_ENV_LOG\"\n" +
		"if [ \"$1\" = env ] && [ \"$2\" = plan ]; then\n" +
		"  printf 'plan ok\\n'\n" +
		"  exit 0\n" +
		"fi\n" +
		"if [ \"$1\" = env ] && [ \"$2\" = create ]; then\n" +
		"  printf 'created via env\\n'\n" +
		"  exit 0\n" +
		"fi\n" +
		"exit 0\n"
	bin := filepath.Join(dir, "sbx")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("write stub: %v", err)
	}
	t.Setenv(envBinary, bin)
	t.Setenv("SBX_ENV_LOG", logPath)
	return logPath
}

func TestEnvPlanAndCreateInvokeSbxEnv(t *testing.T) {
	logPath := newEnvSbxStub(t)
	client := New("/nonexistent.sock")

	out, err := client.EnvPlan(context.Background(), "/work/sbxenv.yaml")
	if err != nil {
		t.Fatalf("EnvPlan: %v", err)
	}
	if !strings.Contains(out, "plan ok") {
		t.Fatalf("EnvPlan output = %q", out)
	}

	var buf strings.Builder
	if err := client.EnvCreate(context.Background(), "/work/sbxenv.yaml", []string{"model=gpt-6", "token=alpha"}, &buf); err != nil {
		t.Fatalf("EnvCreate: %v", err)
	}
	if !strings.Contains(buf.String(), "created via env") {
		t.Fatalf("EnvCreate did not stream output: %q", buf.String())
	}

	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 2 {
		t.Fatalf("calls = %v", lines)
	}
	if lines[0] != "env plan -- /work/sbxenv.yaml" {
		t.Fatalf("plan call = %q", lines[0])
	}
	if lines[1] != "env create --env-arg model=gpt-6 --env-arg token=alpha -- /work/sbxenv.yaml" {
		t.Fatalf("create call = %q", lines[1])
	}
}

func TestEnvCommandsValidateArguments(t *testing.T) {
	client := New("/nonexistent.sock")
	if _, err := client.EnvPlan(context.Background(), "  "); err == nil {
		t.Fatal("EnvPlan accepted an empty path")
	}
	if err := client.EnvCreate(context.Background(), "", nil, nil); err == nil {
		t.Fatal("EnvCreate accepted an empty path")
	}
	if err := client.EnvCreate(context.Background(), "/work/sbxenv.yaml", []string{"missing-equals"}, nil); err == nil {
		t.Fatal("EnvCreate accepted a malformed env argument")
	}
}
