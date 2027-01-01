package sbx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
)

// EnvPlan previews an sbxenv.yaml environment through `sbx env plan`.
func (c *Client) EnvPlan(ctx context.Context, path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", errors.New("sbxenv path is required")
	}
	return c.runCLI(ctx, nil, nil, "env", "plan", "--", path)
}

// EnvCreate creates a sandbox from an sbxenv.yaml through `sbx env create`,
// streaming combined output to out. envArgs are repeated --env-arg name=value
// flags for required environment arguments declared by the file.
func (c *Client) EnvCreate(ctx context.Context, path string, envArgs []string, out io.Writer) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return errors.New("sbxenv path is required")
	}
	args := []string{"env", "create"}
	for _, item := range envArgs {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if !strings.Contains(item, "=") {
			return fmt.Errorf("environment argument %q must be in name=value form", item)
		}
		args = append(args, "--env-arg", item)
	}
	args = append(args, "--", path)
	if out == nil {
		out = io.Discard
	}
	cmd := cliCommand(ctx, args...)
	cmd.Stdout = out
	cmd.Stderr = out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("sbx env create failed: %w", err)
	}
	return nil
}
