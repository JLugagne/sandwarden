package sbx

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// NativeSkill describes one skill installed in the global `sbx skills` store.
type NativeSkill struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Source      string `json:"source,omitempty"`
	Path        string `json:"path,omitempty"`
}

// ListSkills returns every skill installed in `sbx skills`.
func (c *Client) ListSkills(ctx context.Context) ([]NativeSkill, error) {
	raw, _, err := c.runCLIStreams(ctx, nil, nil, "skills", "ls", "--json")
	if err != nil {
		return nil, err
	}
	var skills []NativeSkill
	if err := decodeCLIJSON(raw, &skills); err == nil {
		return skills, nil
	}
	var wrapped struct {
		Skills []NativeSkill `json:"skills"`
	}
	if err := decodeCLIJSON(raw, &wrapped); err != nil {
		return nil, fmt.Errorf("decode skills list: %w", err)
	}
	return wrapped.Skills, nil
}

// AddSkills installs skills from a Git repository URL or GitHub owner/repo shorthand.
// When names is empty all discovered skills are installed.
func (c *Client) AddSkills(ctx context.Context, repo string, names []string, force bool) error {
	repo = strings.TrimSpace(repo)
	if repo == "" {
		return errors.New("repository is required")
	}
	args := []string{"skills", "add"}
	if force {
		args = append(args, "--force")
	}
	for _, name := range cleanNonBlank(names) {
		args = append(args, "--skill", name)
	}
	args = append(args, "--", repo)
	_, err := c.runCLI(ctx, nil, nil, args...)
	return err
}

// ImportSkills imports skills from supported local coding agent directories.
func (c *Client) ImportSkills(ctx context.Context, dryRun, force bool) (string, error) {
	args := []string{"skills", "import"}
	if dryRun {
		args = append(args, "--dry-run")
	}
	if force {
		args = append(args, "--force")
	}
	raw, err := c.runCLI(ctx, nil, nil, args...)
	return string(raw), err
}

// UpdateSkills updates all repository-installed skills, or only the named ones.
func (c *Client) UpdateSkills(ctx context.Context, names ...string) error {
	args := append([]string{"skills", "update", "--"}, cleanNonBlank(names)...)
	_, err := c.runCLI(ctx, nil, nil, args...)
	return err
}

// RemoveSkills removes one or more installed skills from `sbx skills`.
func (c *Client) RemoveSkills(ctx context.Context, names ...string) error {
	cleaned := cleanNonBlank(names)
	if len(cleaned) == 0 {
		return errors.New("at least one skill name is required")
	}
	args := append([]string{"skills", "rm", "--"}, cleaned...)
	_, err := c.runCLI(ctx, nil, nil, args...)
	return err
}
