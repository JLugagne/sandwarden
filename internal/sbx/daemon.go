package sbx

import (
	"context"
	"strings"
)

// DaemonStatus is the parsed output of `sbx daemon status`.
type DaemonStatus struct {
	Running bool
	Socket  string
	Logs    string
}

// DaemonStatus reports whether the sandboxd daemon is running. A "stopped"
// status is a valid answer, so the status line is honoured even when the CLI
// exits non-zero.
func (c *Client) DaemonStatus(ctx context.Context) (DaemonStatus, error) {
	out, err := c.runCLI(ctx, nil, nil, "daemon", "status")
	var status DaemonStatus
	parsed := false
	for _, line := range strings.Split(out, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "status":
			status.Running = daemonStatusRunning(value)
			parsed = true
		case "socket":
			status.Socket = value
		case "logs":
			status.Logs = value
		}
	}
	if !parsed && err != nil {
		return DaemonStatus{}, err
	}
	return status, nil
}

// daemonStatusRunning reads the status word out of the CLI's decorated value,
// such as "● running", "○ stopped" or "not running". sbx prefixes the word
// with a state glyph, so an exact match on the whole value is not enough.
func daemonStatusRunning(value string) bool {
	lower := strings.ToLower(strings.TrimSpace(value))
	if strings.Contains(lower, "not running") || strings.Contains(lower, "stopped") {
		return false
	}
	return strings.Contains(lower, "running")
}

// StartDaemon runs `sbx daemon start`.
func (c *Client) StartDaemon(ctx context.Context) error {
	_, err := c.runCLI(ctx, nil, nil, "daemon", "start")
	return err
}

// RestartDaemon runs `sbx daemon restart` non-interactively. sbx exposes no
// --yes/--force confirmation flag; --no-input is its documented non-interactive
// flag and fails with the command to run instead when an answer is still
// required. On success the version cache is dropped so the next compatibility
// read sees the restarted daemon.
func (c *Client) RestartDaemon(ctx context.Context) error {
	if _, err := c.runCLI(ctx, nil, nil, "daemon", "restart", "--no-input"); err != nil {
		return err
	}
	c.ResetVersionCache()
	return nil
}
