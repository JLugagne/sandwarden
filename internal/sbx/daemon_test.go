package sbx

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDaemonStatusParsesCLIOutput(t *testing.T) {
	newStubSbx(t, "Status: stopped\nSocket: /tmp/sandboxd.sock\nLogs: /tmp/daemon.log\n")
	status, err := New("/nonexistent.sock").DaemonStatus(context.Background())
	if err != nil {
		t.Fatalf("daemon status: %v", err)
	}
	if status.Running {
		t.Fatal("expected a stopped daemon")
	}
	if status.Socket != "/tmp/sandboxd.sock" || status.Logs != "/tmp/daemon.log" {
		t.Fatalf("unexpected status: %+v", status)
	}
}

func TestDaemonStatusRunning(t *testing.T) {
	newStubSbx(t, "Status: running\nSocket: /tmp/sandboxd.sock\n")
	status, err := New("/nonexistent.sock").DaemonStatus(context.Background())
	if err != nil {
		t.Fatalf("daemon status: %v", err)
	}
	if !status.Running {
		t.Fatalf("expected a running daemon: %+v", status)
	}
}

func TestDaemonStatusRunningWithStatusGlyph(t *testing.T) {
	newStubSbx(t, "  Status:  ● running\n  Socket:  /tmp/sandboxd.sock\n  Logs:    /tmp/daemon.log\n")
	status, err := New("/nonexistent.sock").DaemonStatus(context.Background())
	if err != nil {
		t.Fatalf("daemon status: %v", err)
	}
	if !status.Running {
		t.Fatalf("expected a running daemon with the CLI status glyph: %+v", status)
	}
	if status.Socket != "/tmp/sandboxd.sock" || status.Logs != "/tmp/daemon.log" {
		t.Fatalf("unexpected status: %+v", status)
	}
}

func TestDaemonStatusStoppedWithStatusGlyph(t *testing.T) {
	newStubSbx(t, "  Status:  ○ stopped\n  Socket:  /tmp/sandboxd.sock\n")
	status, err := New("/nonexistent.sock").DaemonStatus(context.Background())
	if err != nil {
		t.Fatalf("daemon status: %v", err)
	}
	if status.Running {
		t.Fatalf("expected a stopped daemon with the CLI status glyph: %+v", status)
	}
}

func TestStartDaemonRunsCLI(t *testing.T) {
	logPath := newStubSbx(t, "")
	if err := New("/nonexistent.sock").StartDaemon(context.Background()); err != nil {
		t.Fatalf("start daemon: %v", err)
	}
	calls := stubCalls(t, logPath)
	if len(calls) != 1 || calls[0] != "daemon start" {
		t.Fatalf("expected one 'daemon start' call, got %v", calls)
	}
}

func TestDaemonStatusNotYetRunning(t *testing.T) {
	newStubSbx(t, "Status: not yet running\nSocket: /tmp/sandboxd.sock\n")
	status, err := New("/nonexistent.sock").DaemonStatus(context.Background())
	if err != nil {
		t.Fatalf("daemon status: %v", err)
	}
	if status.Running {
		t.Fatalf("'not yet running' must not be treated as running: %+v", status)
	}
}

func newFailingDaemonSbx(t *testing.T, stdout, stderr string) {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "sbx")
	script := "#!/bin/sh\n"
	if stdout != "" {
		script += "printf '%s' " + "'" + stdout + "'" + "\n"
	}
	if stderr != "" {
		script += "printf '%s' " + "'" + stderr + "' >&2\n"
	}
	script += "exit 1\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("write stub: %v", err)
	}
	t.Setenv(envBinary, bin)
}

func TestDaemonStatusDoesNotSwallowContextCancel(t *testing.T) {
	newFailingDaemonSbx(t, "Status: stopped\n", "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := New("/nonexistent.sock").DaemonStatus(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestDaemonStatusDoesNotSwallowRestartRequired(t *testing.T) {
	newFailingDaemonSbx(t, "Status: stopped\n", "warning: Docker Sandboxes has been updated and needs to restart\n")
	if _, err := New("/nonexistent.sock").DaemonStatus(context.Background()); !errors.Is(err, ErrDaemonRestartRequired) {
		t.Fatalf("expected ErrDaemonRestartRequired, got %v", err)
	}
}

func TestDaemonStatusDoesNotSwallowUnrecognizedStatusOnError(t *testing.T) {
	newFailingDaemonSbx(t, "Status: scrambled\n", "boom\n")
	if _, err := New("/nonexistent.sock").DaemonStatus(context.Background()); err == nil {
		t.Fatal("expected error for unrecognized status on non-zero exit")
	}
}
