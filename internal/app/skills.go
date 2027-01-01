package app

import (
	"context"
	"errors"
	"strings"

	"github.com/JLugagne/sandwarden/internal/kits"
	"github.com/JLugagne/sandwarden/internal/sbx"
)

// StoreInput is the editable registration of a git store.
type StoreInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	URL         string `json:"url"`
	Ref         string `json:"ref"`
	Auth        string `json:"auth"`
}

func validateStoreInput(input StoreInput) error {
	if strings.TrimSpace(input.Name) == "" {
		return errors.New("store name is required")
	}
	if strings.TrimSpace(input.URL) == "" {
		return errors.New("store url is required")
	}
	if err := kits.ValidateAuthURL(input.URL, kits.Auth(strings.TrimSpace(input.Auth))); err != nil {
		return err
	}
	return nil
}

// ListSkills returns every skill installed in the global `sbx skills` store.
func (a *App) ListSkills(ctx context.Context) ([]sbx.NativeSkill, error) {
	return a.Sbx.ListSkills(ctx)
}

// AddSkills installs skills from a Git repository URL or GitHub owner/repo shorthand.
func (a *App) AddSkills(ctx context.Context, repo string, names []string, force bool) error {
	if err := a.Sbx.AddSkills(ctx, repo, names, force); err != nil {
		return err
	}
	a.Notify(TopicSkills)
	return nil
}

// ImportSkills imports skills from supported local coding agent directories.
func (a *App) ImportSkills(ctx context.Context, dryRun, force bool) (string, error) {
	output, err := a.Sbx.ImportSkills(ctx, dryRun, force)
	if err != nil {
		return output, err
	}
	if !dryRun {
		a.Notify(TopicSkills)
	}
	return output, nil
}

// UpdateSkills updates all repository-installed skills, or only the named ones.
func (a *App) UpdateSkills(ctx context.Context, names ...string) error {
	if err := a.Sbx.UpdateSkills(ctx, names...); err != nil {
		return err
	}
	a.Notify(TopicSkills)
	return nil
}

// RemoveSkills removes one or more installed skills from `sbx skills`.
func (a *App) RemoveSkills(ctx context.Context, names ...string) error {
	if err := a.Sbx.RemoveSkills(ctx, names...); err != nil {
		return err
	}
	a.Notify(TopicSkills)
	return nil
}
