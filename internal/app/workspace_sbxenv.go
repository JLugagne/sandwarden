package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/JLugagne/sandwarden/internal/fleet"
)

const workspaceSbxenvFile = "sbxenv.yaml"

// WorkspaceSbxenvWorkspace is one workspace row hydrated from a project
// folder's sbxenv.yaml.
type WorkspaceSbxenvWorkspace struct {
	Path     string `json:"path"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"read_only"`
}

// WorkspaceSbxenvValues are the create-form fields an existing sbxenv.yaml
// carries. Fields sbxenv cannot express are absent.
type WorkspaceSbxenvValues struct {
	Name       string                     `json:"name"`
	Agent      string                     `json:"agent"`
	Workspaces []WorkspaceSbxenvWorkspace `json:"workspaces"`
	Clone      bool                       `json:"clone"`
	Kits       []string                   `json:"kits"`
	KitArgs    []string                   `json:"kit_args"`
	Env        []string                   `json:"env"`
	Publish    []string                   `json:"publish"`
}

// WorkspaceSbxenv is the probe result for <folder>/sbxenv.yaml. Exists is true
// even when Error is set (the file is there but could not be decoded).
type WorkspaceSbxenv struct {
	Folder string                 `json:"folder"`
	Path   string                 `json:"path"`
	Exists bool                   `json:"exists"`
	Error  string                 `json:"error,omitempty"`
	Values *WorkspaceSbxenvValues `json:"values,omitempty"`
}

// InspectWorkspaceSbxenv checks whether folder already holds an sbxenv.yaml
// and, when it does, parses it into the fields the create form can load.
func (a *App) InspectWorkspaceSbxenv(folder string) (WorkspaceSbxenv, error) {
	folder = strings.TrimSpace(folder)
	if folder == "" {
		return WorkspaceSbxenv{}, errors.New("folder is required")
	}
	folder = fleet.ExpandHome(folder)
	if abs, err := filepath.Abs(folder); err == nil {
		folder = abs
	}
	folder = filepath.Clean(folder)
	target := filepath.Join(folder, workspaceSbxenvFile)
	out := WorkspaceSbxenv{Folder: folder, Path: target}
	info, err := os.Stat(target)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if !info.Mode().IsRegular() {
		out.Exists = true
		out.Error = "sbxenv.yaml is not a regular file"
		return out, nil
	}
	out.Exists = true
	data, err := os.ReadFile(target)
	if err != nil {
		out.Error = err.Error()
		return out, nil
	}
	values, err := parseWorkspaceSbxenv(data, folder)
	if err != nil {
		out.Error = err.Error()
		return out, nil
	}
	out.Values = values
	return out, nil
}

func parseWorkspaceSbxenv(data []byte, folder string) (*WorkspaceSbxenvValues, error) {
	var env fleet.Sbxenv
	if err := strictYAML(data, &env); err != nil {
		return nil, err
	}
	sb := &fleet.Sandbox{Sbxenv: &env, Spec: fleet.NewMixin(""), App: fleet.SandboxApp{}}
	fleet.ApplySbxenvToSandbox(sb)
	agent := strings.TrimSpace(sb.Spec.Agent())
	if agent == "" {
		return nil, errors.New("sbxenv.yaml has no agent")
	}
	values := &WorkspaceSbxenvValues{
		Name:       strings.TrimSpace(env.Name),
		Agent:      agent,
		Workspaces: []WorkspaceSbxenvWorkspace{},
		Kits:       []string{},
		KitArgs:    []string{},
		Env:        []string{},
		Publish:    []string{},
	}
	if create := sb.App.Create; create != nil {
		values.Clone = create.Clone
		for _, raw := range create.Workspaces {
			path, target, readOnly := fleet.ParseWorkspaceEntry(raw)
			if strings.TrimSpace(path) == "" {
				continue
			}
			values.Workspaces = append(values.Workspaces, WorkspaceSbxenvWorkspace{
				Path:     resolveWorkspaceRelativePath(folder, path),
				Target:   target,
				ReadOnly: readOnly,
			})
		}
		for _, ref := range create.Kits {
			values.Kits = append(values.Kits, resolveWorkspaceKitRef(folder, ref))
		}
		values.KitArgs = append(values.KitArgs, create.KitArgs...)
		values.Publish = append(values.Publish, create.Publish...)
	}
	vars := sb.Spec.Env()
	keys := make([]string, 0, len(vars))
	for key := range vars {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		values.Env = append(values.Env, key+"="+vars[key])
	}
	return values, nil
}

func resolveWorkspaceRelativePath(folder, path string) string {
	path = fleet.ExpandHome(strings.TrimSpace(path))
	if path == "" || filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Clean(filepath.Join(folder, path))
}

func resolveWorkspaceKitRef(folder, ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" || filepath.IsAbs(ref) {
		return ref
	}
	if ref == "." || ref == ".." || strings.HasPrefix(ref, "./") || strings.HasPrefix(ref, "../") || strings.HasSuffix(ref, ".zip") {
		return filepath.Clean(filepath.Join(folder, ref))
	}
	return ref
}

// workspaceSbxenvDir returns the host folder that receives the project
// sbxenv.yaml: the first writable workspace entry.
func workspaceSbxenvDir(workspaces []string) string {
	for _, raw := range workspaces {
		path, _, readOnly := fleet.ParseWorkspaceEntry(raw)
		if readOnly {
			continue
		}
		path = fleet.ExpandHome(strings.TrimSpace(path))
		if path == "" {
			continue
		}
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
		return filepath.Clean(path)
	}
	return ""
}

// writeWorkspaceSbxenv writes the new sandbox's corresponding sbxenv.yaml into
// its primary workspace folder. An existing file is never replaced: the job
// output points the user at loading it instead.
func writeWorkspaceSbxenv(w io.Writer, s *fleet.Sandbox, workspaces []string) error {
	if s == nil {
		return nil
	}
	dir := workspaceSbxenvDir(workspaces)
	if dir == "" {
		return nil
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		// A workspace that is not an existing local directory (for example a
		// read-only or remote path) has no project folder to write into.
		return nil
	}
	target := filepath.Join(dir, workspaceSbxenvFile)
	if _, err := os.Lstat(target); err == nil {
		fmt.Fprintf(w, "workspace config: %s already exists; left untouched (load it instead of replacing it)\n", target)
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	rendered, err := renderSbxenv(s)
	if err != nil {
		return err
	}
	if err := writeFileAtomic(target, rendered.Document); err != nil {
		return fmt.Errorf("write %s: %w", target, err)
	}
	fmt.Fprintf(w, "workspace config: wrote %s\n", target)
	return nil
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".sbxenv-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
