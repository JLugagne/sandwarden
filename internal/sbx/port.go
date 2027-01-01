package sbx

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// ListPorts returns the published ports for sandbox by running `sbx port ls <sandbox> --json`.
func (c *Client) ListPorts(ctx context.Context, sandbox string) ([]PublishedPort, error) {
	sandbox = strings.TrimSpace(sandbox)
	if sandbox == "" {
		return nil, errors.New("sandbox name is required")
	}
	raw, _, err := c.runCLIStreams(ctx, nil, nil, "port", "ls", "--json", "--", sandbox)
	if err != nil {
		return nil, err
	}
	var ports []PublishedPort
	if err := decodeCLIJSON(raw, &ports); err == nil {
		return ports, nil
	}
	var wrapped struct {
		Ports []PublishedPort `json:"ports"`
	}
	if err := decodeCLIJSON(raw, &wrapped); err != nil {
		return nil, fmt.Errorf("decode port list: %w", err)
	}
	return wrapped.Ports, nil
}

// PublishPorts publishes one or more port specs ([[HOST_IP:]HOST_PORT:]SANDBOX_PORT[/PROTOCOL])
// on sandbox via `sbx port publish`.
func (c *Client) PublishPorts(ctx context.Context, sandbox string, specs ...string) error {
	sandbox = strings.TrimSpace(sandbox)
	if sandbox == "" {
		return errors.New("sandbox name is required")
	}
	cleaned := cleanNonBlank(specs)
	if len(cleaned) == 0 {
		return errors.New("at least one port spec is required")
	}
	args := append([]string{"port", "publish", "--", sandbox}, cleaned...)
	_, err := c.runCLI(ctx, nil, nil, args...)
	return err
}

// UnpublishPorts removes one or more port specs from sandbox via `sbx port unpublish`.
func (c *Client) UnpublishPorts(ctx context.Context, sandbox string, specs ...string) error {
	sandbox = strings.TrimSpace(sandbox)
	if sandbox == "" {
		return errors.New("sandbox name is required")
	}
	cleaned := cleanNonBlank(specs)
	if len(cleaned) == 0 {
		return errors.New("at least one port spec is required")
	}
	args := append([]string{"port", "unpublish", "--", sandbox}, cleaned...)
	_, err := c.runCLI(ctx, nil, nil, args...)
	return err
}

func cleanNonBlank(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
