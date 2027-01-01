package desktop

import "github.com/JLugagne/sandwarden/internal/sbx"

// ListSkills returns every skill installed in the global `sbx skills` store.
func (d *Desktop) ListSkills() ([]sbx.NativeSkill, error) {
	return d.app.ListSkills(d.root)
}

// AddSkills installs skills from a Git repository URL or GitHub owner/repo shorthand.
func (d *Desktop) AddSkills(repo string, names []string, force bool) error {
	return d.app.AddSkills(d.root, repo, names, force)
}

// ImportSkills imports skills from supported local coding agent directories.
func (d *Desktop) ImportSkills(dryRun, force bool) (string, error) {
	return d.app.ImportSkills(d.root, dryRun, force)
}

// UpdateSkills updates all repository-installed skills, or only the named ones.
func (d *Desktop) UpdateSkills(names []string) error {
	return d.app.UpdateSkills(d.root, names...)
}

// RemoveSkills removes one or more installed skills from `sbx skills`.
func (d *Desktop) RemoveSkills(names []string) error {
	return d.app.RemoveSkills(d.root, names...)
}
