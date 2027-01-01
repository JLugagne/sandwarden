package sbx

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// DaemonStatus is the parsed output of `sbx daemon status`.
type DaemonStatus struct {
	Running bool
	Socket  string
	Logs    string
}

// DaemonStatus reports whether the sandboxd daemon is running. A recognized
// "stopped" status is a valid answer, so it is honoured even when the CLI exits
// non-zero (unless ctx was cancelled or a daemon restart is required).
func (c *Client) DaemonStatus(ctx context.Context) (DaemonStatus, error) {
	out, _, err := c.runCLIStreams(ctx, nil, nil, "daemon", "status")
	var status DaemonStatus
	parsed := false
	recognized := false
	for _, line := range strings.Split(out, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "status":
			status.Running, recognized = parseDaemonRunning(value)
			parsed = true
		case "socket":
			status.Socket = value
		case "logs":
			status.Logs = value
		}
	}
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, ErrDaemonRestartRequired) {
			return DaemonStatus{}, err
		}
		if !parsed || !recognized || status.Running {
			return DaemonStatus{}, err
		}
		return status, nil
	}
	if !parsed || !recognized {
		return DaemonStatus{}, fmt.Errorf("unrecognized sandboxd status output: %q", strings.TrimSpace(out))
	}
	return status, nil
}

// parseDaemonRunning reads the status word out of the CLI's decorated value,
// such as "● running", "○ stopped", "not running" or "not yet running". It
// returns (running, recognized) so unrecognized states are not silently treated
// as stopped on a failing command.
func parseDaemonRunning(value string) (bool, bool) {
	lower := strings.ToLower(strings.TrimSpace(value))
	lower = strings.TrimLeftFunc(lower, func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
	})
	switch {
	case strings.HasPrefix(lower, "not yet running"),
		strings.HasPrefix(lower, "not running"),
		strings.HasPrefix(lower, "not started"),
		strings.HasPrefix(lower, "stopped"),
		strings.HasPrefix(lower, "inactive"),
		strings.HasPrefix(lower, "down"):
		return false, true
	case lower == "running" || strings.HasPrefix(lower, "running ") || strings.HasPrefix(lower, "running("):
		return true, true
	default:
		return false, false
	}
}

// daemonStatusRunning reports whether a decorated status value indicates a
// running daemon.
func daemonStatusRunning(value string) bool {
	running, _ := parseDaemonRunning(value)
	return running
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
