package sbx

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
)

// ListSandboxes returns every sandbox known to the daemon.
func (c *Client) ListSandboxes(ctx context.Context) ([]Sandbox, error) {
	var out []Sandbox
	if err := c.doJSON(ctx, http.MethodGet, "/sandbox", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// InspectSandbox returns the daemon's description of one sandbox.
func (c *Client) InspectSandbox(ctx context.Context, name string) (Sandbox, error) {
	var out Sandbox
	err := c.doJSON(ctx, http.MethodGet, "/sandbox/"+url.PathEscape(name), nil, &out)
	return out, err
}

// DeleteSandbox removes a sandbox. force removes it even with an open session.
func (c *Client) DeleteSandbox(ctx context.Context, name string, force bool) error {
	path := "/sandbox/" + url.PathEscape(name)
	if force {
		path += "?force=true"
	}
	return c.doJSON(ctx, http.MethodDelete, path, nil, nil)
}

// StartSandbox boots a stopped sandbox's VM.
func (c *Client) StartSandbox(ctx context.Context, name string) error {
	return c.doJSON(ctx, http.MethodPost, "/sandbox/"+url.PathEscape(name)+"/start", nil, nil)
}

// StopSandbox stops a sandbox's VM without removing it.
func (c *Client) StopSandbox(ctx context.Context, name string) error {
	return c.doJSON(ctx, http.MethodPost, "/sandbox/"+url.PathEscape(name)+"/stop", nil, nil)
}

// MountFolder bind-mounts hostPath inside the sandbox at the same path using
// the sbx CLI. Since sbx v0.54+, mounts persist across stop/start.
func (c *Client) MountFolder(ctx context.Context, sandbox, hostPath string, readOnly bool) error {
	return c.MountFolderAt(ctx, sandbox, hostPath, "", readOnly)
}

// UnmountFolder revokes a mounted host path via `sbx umount`. Since sbx
// v0.54+, this works on both running and stopped sandboxes and removes the
// saved mount so it is not restored on next start.
func (c *Client) UnmountFolder(ctx context.Context, sandbox, hostPath string, _ bool) error {
	return c.UnmountFolderAt(ctx, sandbox, hostPath, "")
}

// Mounts returns the sandbox's runtime mounts by parsing `sbx inspect --json`.
// The daemon exposes no REST listing for them.
func (c *Client) Mounts(ctx context.Context, sandbox string) ([]MountInfo, error) {
	detail, err := c.InspectDetail(ctx, sandbox)
	if err != nil {
		return nil, err
	}
	mounts := detail.RuntimeMounts
	if len(mounts) == 0 {
		mounts = detail.Mounts
	}
	return mounts, nil
}

// MountFolderAt bind-mounts hostPath inside the sandbox at target. An empty
// target uses the same-path convention. Since sbx v0.54+, mounts persist
// across stop/start.
func (c *Client) MountFolderAt(ctx context.Context, sandbox, hostPath, target string, readOnly bool) error {
	if err := validateMountPaths(hostPath, target); err != nil {
		return err
	}
	defer forgetInspect(ctx, sandbox)
	spec := hostPath
	if target != "" {
		spec += ":" + target
	}
	if readOnly {
		if target == "" {
			spec += "::ro"
		} else {
			spec += ":ro"
		}
	}
	_, err := c.runCLI(ctx, nil, nil, "mount", sandbox, spec)
	return err
}

// UnmountFolderAt revokes a bind mount created by MountFolderAt via `sbx umount`.
// Since sbx v0.54+, this works on both running and stopped sandboxes and
// removes the saved mount directly.
func (c *Client) UnmountFolderAt(ctx context.Context, sandbox, hostPath, target string) error {
	if err := validateMountPaths(hostPath, target); err != nil {
		return err
	}
	defer forgetInspect(ctx, sandbox)
	spec := hostPath
	if target != "" {
		spec += ":" + target
	}
	_, err := c.runCLI(ctx, nil, nil, "umount", sandbox, spec)
	return err
}

func validateMountPaths(hostPath, target string) error {
	if strings.Contains(hostPath, ":") {
		return fmt.Errorf("mount host path %q must not contain ':'", hostPath)
	}
	if strings.Contains(target, ":") {
		return fmt.Errorf("mount target path %q must not contain ':'", target)
	}
	return nil
}

// MkdirAll creates a directory tree inside a running sandbox. It prepares
// bind-mount targets that may not exist yet and tolerates existing paths.
func (c *Client) MkdirAll(ctx context.Context, sandbox, path string) error {
	_, err := c.runCLI(ctx, nil, nil, "exec", sandbox, "mkdir", "-p", "--", path)
	return err
}

// InspectDetail parses `sbx inspect --json`, the only source of runtime mounts,
// kit references and image metadata. The daemon exposes no REST equivalent.
func (c *Client) InspectDetail(ctx context.Context, sandbox string) (InspectDetail, error) {
	if detail, ok := cachedInspect(ctx, sandbox); ok {
		return detail, nil
	}
	raw, _, err := c.runCLIStreams(ctx, nil, nil, "inspect", sandbox, "--json")
	if err != nil {
		return InspectDetail{}, err
	}
	var detail InspectDetail
	if err := decodeCLIJSON(raw, &detail); err != nil {
		return InspectDetail{}, errors.Join(errors.New("decode inspect output"), err)
	}
	storeInspect(ctx, sandbox, detail)
	return detail, nil
}

// RunSandbox attaches to a sandbox with the sbx CLI, inheriting the current
// terminal.
func (c *Client) RunSandbox(ctx context.Context, name string, args []string) error {
	argv := []string{"run"}
	if strings.TrimSpace(name) != "" {
		argv = append(argv, "--name", name)
	}
	if len(args) > 0 {
		argv = append(argv, "--")
		argv = append(argv, args...)
	}
	cmd := exec.CommandContext(ctx, BinaryPath(), argv...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// RunCLI executes the sbx binary with inherited stdio, for the CLI
// passthrough.
func (c *Client) RunCLI(ctx context.Context, args []string) error {
	cmd := exec.CommandContext(ctx, BinaryPath(), args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
