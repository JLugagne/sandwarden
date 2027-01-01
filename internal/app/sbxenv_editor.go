package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/JLugagne/sandwarden/internal/fleet"
	"github.com/goccy/go-yaml"
)

// SbxenvKV is one key/value row of an sbxenv.yaml mapping.
type SbxenvKV struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// SbxenvArgValue is one kit argument row.
type SbxenvArgValue struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// SbxenvKitForm is one kits: entry with its declared arguments.
type SbxenvKitForm struct {
	Source string           `json:"source"`
	Args   []SbxenvArgValue `json:"args"`
}

// SbxenvArgForm is one environment args: declaration.
type SbxenvArgForm struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Default     *string  `json:"default"`
	Required    bool     `json:"required"`
	Pattern     string   `json:"pattern"`
	Enum        []string `json:"enum"`
}

// SbxenvWorkspaceForm is the primary workspace block.
type SbxenvWorkspaceForm struct {
	Path  string `json:"path"`
	Clone bool   `json:"clone"`
}

// SbxenvAdditionalWorkspaceForm is one extra workspace entry.
type SbxenvAdditionalWorkspaceForm struct {
	Path     string `json:"path"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"readOnly"`
}

// SbxenvMountForm is one sandbox-path to host-directory mount.
type SbxenvMountForm struct {
	Target   string `json:"target"`
	HostPath string `json:"hostPath"`
}

// SbxenvSandboxOptionsForm mirrors sbxenv sandboxOptions.
type SbxenvSandboxOptionsForm struct {
	Template            string   `json:"template"`
	Memory              string   `json:"memory"`
	CPUs                int      `json:"cpus"`
	RootSize            string   `json:"rootSize"`
	DockerSize          string   `json:"dockerSize"`
	ClonedWorkspaceSize string   `json:"clonedWorkspaceSize"`
	PullPolicy          string   `json:"pullPolicy"`
	Skills              string   `json:"skills"`
	Display             *bool    `json:"display"`
	GPU                 *bool    `json:"gpu"`
	Fuse                *bool    `json:"fuse"`
	Nested              *bool    `json:"nested"`
	USB                 []string `json:"usb"`
	WritableEnvFiles    *bool    `json:"writableEnvFiles"`
}

// SbxenvSecretSourceForm is a value/ref/command secret source.
type SbxenvSecretSourceForm struct {
	Ref      string `json:"ref"`
	Command  string `json:"command"`
	Value    string `json:"value"`
	NoVerify bool   `json:"noVerify"`
	Refresh  string `json:"refresh"`
	Backend  string `json:"backend"`
	Snapshot bool   `json:"snapshot"`
}

// SbxenvSecretForm is one sandbox-scoped secret.
type SbxenvSecretForm struct {
	Service string `json:"service"`
	SbxenvSecretSourceForm
}

// SbxenvBindingForm approves a credential mechanism for one service.
type SbxenvBindingForm struct {
	Service       string   `json:"service"`
	APIKeyDomains []string `json:"apiKeyDomains"`
	OAuthDomains  []string `json:"oauthDomains"`
}

// SbxenvRegistryForm is one private registry credential.
type SbxenvRegistryForm struct {
	Host     string                  `json:"host"`
	Secret   SbxenvSecretSourceForm  `json:"secret"`
	Username *SbxenvSecretSourceForm `json:"username,omitempty"`
}

// SbxenvMCPServerForm is one MCP server registration.
type SbxenvMCPServerForm struct {
	Name    string   `json:"name"`
	URL     string   `json:"url"`
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

// SbxenvMCPForm is the mcp: block.
type SbxenvMCPForm struct {
	Servers []SbxenvMCPServerForm `json:"servers"`
}

// SbxenvPortForm is one published port.
type SbxenvPortForm struct {
	Sandbox  int    `json:"sandbox"`
	Host     int    `json:"host"`
	Protocol string `json:"protocol"`
	HostIP   string `json:"hostIP"`
}

// SbxenvLifecycleCommandForm is one host-side lifecycle command.
type SbxenvLifecycleCommandForm struct {
	Name    string `json:"name"`
	Command string `json:"command"`
	Workdir string `json:"workdir"`
	Timeout string `json:"timeout"`
}

// SbxenvLifecycleForm groups host lifecycle commands by phase.
type SbxenvLifecycleForm struct {
	Initialize []SbxenvLifecycleCommandForm `json:"initialize"`
	PostCreate []SbxenvLifecycleCommandForm `json:"postCreate"`
	PreRemove  []SbxenvLifecycleCommandForm `json:"preRemove"`
}

// SbxenvForm is the complete, UI-friendly sbxenv.yaml document.
type SbxenvForm struct {
	SchemaVersion        int                             `json:"schemaVersion"`
	Name                 string                          `json:"name"`
	Args                 []SbxenvArgForm                 `json:"args"`
	Agent                string                          `json:"agent"`
	Entrypoint           []string                        `json:"entrypoint"`
	EntrypointPresent    bool                            `json:"entrypointPresent,omitempty"`
	Cmd                  []string                        `json:"cmd"`
	CmdPresent           bool                            `json:"cmdPresent,omitempty"`
	Kits                 []SbxenvKitForm                 `json:"kits"`
	Workspace            *SbxenvWorkspaceForm            `json:"workspace,omitempty"`
	AdditionalWorkspaces []SbxenvAdditionalWorkspaceForm `json:"additionalWorkspaces"`
	Mounts               []SbxenvMountForm               `json:"mounts"`
	Env                  []SbxenvKV                      `json:"env"`
	SandboxOptions       *SbxenvSandboxOptionsForm       `json:"sandboxOptions,omitempty"`
	Secrets              []SbxenvSecretForm              `json:"secrets"`
	Bindings             []SbxenvBindingForm             `json:"bindings"`
	Registries           []SbxenvRegistryForm            `json:"registries"`
	MCP                  *SbxenvMCPForm                  `json:"mcp,omitempty"`
	Ports                []SbxenvPortForm                `json:"ports"`
	Lifecycle            *SbxenvLifecycleForm            `json:"lifecycle,omitempty"`
}

// SbxenvFileView is an opened/saved sbxenv.yaml file plus its editor form.
type SbxenvFileView struct {
	Path     string     `json:"path"`
	Folder   string     `json:"folder"`
	Exists   bool       `json:"exists"`
	Raw      string     `json:"raw"`
	Document SbxenvForm `json:"document"`
}

func defaultSbxenvForm() SbxenvForm {
	return SbxenvForm{
		SchemaVersion:        fleet.SbxenvSchemaVersion,
		Agent:                "claude",
		Args:                 []SbxenvArgForm{},
		Entrypoint:           []string{},
		Cmd:                  []string{},
		Kits:                 []SbxenvKitForm{},
		Workspace:            &SbxenvWorkspaceForm{Path: "."},
		AdditionalWorkspaces: []SbxenvAdditionalWorkspaceForm{},
		Mounts:               []SbxenvMountForm{},
		Env:                  []SbxenvKV{},
		SandboxOptions:       &SbxenvSandboxOptionsForm{USB: []string{}},
		Secrets:              []SbxenvSecretForm{},
		Bindings:             []SbxenvBindingForm{},
		Registries:           []SbxenvRegistryForm{},
		MCP:                  &SbxenvMCPForm{Servers: []SbxenvMCPServerForm{}},
		Ports:                []SbxenvPortForm{},
		Lifecycle:            &SbxenvLifecycleForm{Initialize: []SbxenvLifecycleCommandForm{}, PostCreate: []SbxenvLifecycleCommandForm{}, PreRemove: []SbxenvLifecycleCommandForm{}},
	}
}

func resolveSbxenvFilePath(path string) (filePath, folder string, err error) {
	raw := strings.TrimSpace(path)
	if raw == "" {
		return "", "", errors.New("sbxenv.yaml path is required")
	}
	raw = fleet.ExpandHome(raw)
	if abs, err := filepath.Abs(raw); err == nil {
		raw = abs
	}
	raw = filepath.Clean(raw)
	info, statErr := os.Stat(raw)
	if statErr == nil {
		if info.IsDir() {
			return filepath.Join(raw, workspaceSbxenvFile), raw, nil
		}
		return raw, filepath.Dir(raw), nil
	}
	if !errors.Is(statErr, os.ErrNotExist) {
		return "", "", statErr
	}
	lower := strings.ToLower(raw)
	if strings.HasSuffix(lower, ".yaml") || strings.HasSuffix(lower, ".yml") {
		return raw, filepath.Dir(raw), nil
	}
	return filepath.Join(raw, workspaceSbxenvFile), raw, nil
}

// OpenSbxenvFile reads an sbxenv.yaml (or any explicit YAML path) into the full
// editor form. A missing path yields an empty default document so choosing a
// new project folder can start a fresh sbxenv.yaml.
func (a *App) OpenSbxenvFile(path string) (SbxenvFileView, error) {
	filePath, folder, err := resolveSbxenvFilePath(path)
	if err != nil {
		return SbxenvFileView{}, err
	}
	out := SbxenvFileView{Path: filePath, Folder: folder}
	info, err := os.Stat(filePath)
	if errors.Is(err, os.ErrNotExist) {
		out.Document = defaultSbxenvForm()
		return out, nil
	}
	if err != nil {
		return SbxenvFileView{}, err
	}
	if !info.Mode().IsRegular() {
		return SbxenvFileView{}, fmt.Errorf("%s is not a regular file", filePath)
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		return SbxenvFileView{}, err
	}
	env, err := parseSbxenvBytes(data)
	if err != nil {
		return SbxenvFileView{}, fmt.Errorf("parse %s: %w", filePath, err)
	}
	out.Exists = true
	out.Raw = string(data)
	out.Document = formFromSbxenv(env)
	return out, nil
}

// SaveSbxenvFile validates, serializes and atomically writes the edited
// sbxenv.yaml, returning the normalized document.
func (a *App) SaveSbxenvFile(path string, form SbxenvForm) (SbxenvFileView, error) {
	filePath, folder, err := resolveSbxenvFilePath(path)
	if err != nil {
		return SbxenvFileView{}, err
	}
	env, err := sbxenvFromForm(form)
	if err != nil {
		return SbxenvFileView{}, err
	}
	raw := ""
	if existing, readErr := os.ReadFile(filePath); readErr == nil {
		raw = string(existing)
	} else if !errors.Is(readErr, os.ErrNotExist) {
		return SbxenvFileView{}, readErr
	}
	patched, err := patchSbxenvYAMLWithEnv(raw, env)
	if err != nil {
		return SbxenvFileView{}, err
	}
	data := []byte(patched)
	if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
		return SbxenvFileView{}, err
	}
	if err := writeFileAtomic(filePath, data); err != nil {
		return SbxenvFileView{}, fmt.Errorf("write %s: %w", filePath, err)
	}
	return SbxenvFileView{
		Path:     filePath,
		Folder:   folder,
		Exists:   true,
		Raw:      string(data),
		Document: formFromSbxenv(env),
	}, nil
}

// ValidateSbxenv runs `sbx env plan` against an sbxenv.yaml.
func (a *App) ValidateSbxenv(ctx context.Context, path string) (KitValidation, error) {
	filePath, _, err := resolveSbxenvFilePath(path)
	if err != nil {
		return KitValidation{}, err
	}
	output, err := a.Sbx.EnvPlan(ctx, filePath)
	if err != nil {
		return KitValidation{OK: false, Output: err.Error()}, nil
	}
	return KitValidation{OK: true, Output: output}, nil
}

func parseSbxenvBytes(data []byte) (*fleet.Sbxenv, error) {
	var env fleet.Sbxenv
	if err := strictYAML(data, &env); err != nil {
		return nil, err
	}
	if env.SchemaVersion == 0 {
		env.SchemaVersion = fleet.SbxenvSchemaVersion
	}
	return &env, nil
}

func formFromSbxenv(env *fleet.Sbxenv) SbxenvForm {
	if env == nil {
		return defaultSbxenvForm()
	}
	form := defaultSbxenvForm()
	form.SchemaVersion = env.SchemaVersion
	form.Name = env.Name
	form.Agent = env.Agent
	if env.Entrypoint != nil {
		form.Entrypoint = append([]string{}, (*env.Entrypoint)...)
		form.EntrypointPresent = true
	}
	if env.Cmd != nil {
		form.Cmd = append([]string{}, (*env.Cmd)...)
		form.CmdPresent = true
	}
	if env.Workspace != nil {
		form.Workspace = &SbxenvWorkspaceForm{Path: env.Workspace.Path, Clone: env.Workspace.Clone}
	} else {
		form.Workspace = nil
	}
	for _, ws := range env.AdditionalWorkspaces {
		form.AdditionalWorkspaces = append(form.AdditionalWorkspaces, SbxenvAdditionalWorkspaceForm{
			Path: ws.Path, Target: ws.Target, ReadOnly: ws.ReadOnly,
		})
	}
	for _, item := range env.Kits {
		form.Kits = append(form.Kits, kitFormFromEntry(item))
	}
	argNames := sortedKeys(env.Args)
	for _, name := range argNames {
		arg := env.Args[name]
		form.Args = append(form.Args, SbxenvArgForm{
			Name: name, Description: arg.Description, Default: cloneStringPointer(arg.Default),
			Required: arg.Required, Pattern: arg.Pattern, Enum: append([]string{}, arg.Enum...),
		})
	}
	for _, item := range env.Env {
		form.Env = append(form.Env, SbxenvKV{Key: fmt.Sprint(item.Key), Value: sbxenvScalarString(item.Value)})
	}
	mountTargets := sortedKeys(env.Mounts)
	for _, target := range mountTargets {
		form.Mounts = append(form.Mounts, SbxenvMountForm{Target: target, HostPath: env.Mounts[target]})
	}
	form.SandboxOptions = sandboxOptionsFormFromFleet(env.SandboxOptions)
	for _, service := range sortedKeys(env.Secrets) {
		secret := env.Secrets[service]
		form.Secrets = append(form.Secrets, SbxenvSecretForm{
			Service:                service,
			SbxenvSecretSourceForm: secretSourceFormFromFleet(&secret),
		})
	}
	for _, service := range sortedKeys(env.Bindings) {
		binding := env.Bindings[service]
		row := SbxenvBindingForm{Service: service, APIKeyDomains: []string{}, OAuthDomains: []string{}}
		if binding.APIKey != nil {
			row.APIKeyDomains = append(row.APIKeyDomains, binding.APIKey.Domains...)
		}
		if binding.OAuth != nil {
			row.OAuthDomains = append(row.OAuthDomains, binding.OAuth.Domains...)
		}
		form.Bindings = append(form.Bindings, row)
	}
	for _, host := range sortedKeys(env.Registries) {
		registry := env.Registries[host]
		row := SbxenvRegistryForm{Host: host, Secret: secretSourceFormFromFleet(registry.Secret)}
		if registry.Username != nil {
			username := secretSourceFormFromFleet(registry.Username)
			row.Username = &username
		}
		form.Registries = append(form.Registries, row)
	}
	if env.MCP != nil {
		form.MCP = &SbxenvMCPForm{Servers: []SbxenvMCPServerForm{}}
		for _, server := range env.MCP.Servers {
			form.MCP.Servers = append(form.MCP.Servers, SbxenvMCPServerForm{
				Name: server.Name, URL: server.URL, Command: server.Command, Args: append([]string{}, server.Args...),
			})
		}
	}
	for _, port := range env.Ports {
		form.Ports = append(form.Ports, SbxenvPortForm{
			Sandbox: port.Sandbox, Host: port.Host, Protocol: port.Protocol, HostIP: port.HostIP,
		})
	}
	if env.Lifecycle != nil {
		form.Lifecycle = &SbxenvLifecycleForm{
			Initialize: lifecycleCommandsFromFleet(env.Lifecycle.Initialize),
			PostCreate: lifecycleCommandsFromFleet(env.Lifecycle.PostCreate),
			PreRemove:  lifecycleCommandsFromFleet(env.Lifecycle.PreRemove),
		}
	}
	return form
}

func kitFormFromEntry(raw any) SbxenvKitForm {
	row := SbxenvKitForm{Args: []SbxenvArgValue{}}
	switch v := raw.(type) {
	case string:
		row.Source = strings.TrimSpace(v)
	case fleet.SbxenvKitEntry:
		row.Source = strings.TrimSpace(v.Source)
		row.Args = argValuesFromMapSlice(v.Args)
	case *fleet.SbxenvKitEntry:
		if v != nil {
			row.Source = strings.TrimSpace(v.Source)
			row.Args = argValuesFromMapSlice(v.Args)
		}
	case map[string]any:
		if source, ok := v["source"].(string); ok {
			row.Source = strings.TrimSpace(source)
		}
		switch args := v["args"].(type) {
		case map[string]any:
			for _, key := range sortedKeys(args) {
				row.Args = append(row.Args, SbxenvArgValue{Name: key, Value: fmt.Sprint(args[key])})
			}
		case yaml.MapSlice:
			row.Args = argValuesFromMapSlice(args)
		}
	case yaml.MapSlice:
		for _, item := range v {
			switch fmt.Sprint(item.Key) {
			case "source":
				row.Source = strings.TrimSpace(fmt.Sprint(item.Value))
			case "args":
				switch args := item.Value.(type) {
				case map[string]any:
					for _, key := range sortedKeys(args) {
						row.Args = append(row.Args, SbxenvArgValue{Name: key, Value: fmt.Sprint(args[key])})
					}
				case yaml.MapSlice:
					row.Args = argValuesFromMapSlice(args)
				}
			}
		}
	}
	return row
}

func argValuesFromMapSlice(items yaml.MapSlice) []SbxenvArgValue {
	out := make([]SbxenvArgValue, 0, len(items))
	for _, item := range items {
		out = append(out, SbxenvArgValue{Name: fmt.Sprint(item.Key), Value: sbxenvScalarString(item.Value)})
	}
	return out
}

func sandboxOptionsFormFromFleet(in *fleet.SbxenvSandboxOptions) *SbxenvSandboxOptionsForm {
	if in == nil {
		return &SbxenvSandboxOptionsForm{USB: []string{}}
	}
	return &SbxenvSandboxOptionsForm{
		Template: in.Template, Memory: in.Memory, CPUs: in.CPUs,
		RootSize: in.RootSize, DockerSize: in.DockerSize, ClonedWorkspaceSize: in.ClonedWorkspaceSize,
		PullPolicy: in.PullPolicy, Skills: in.Skills,
		Display: cloneBoolPointer(in.Display), GPU: cloneBoolPointer(in.GPU),
		Fuse: cloneBoolPointer(in.Fuse), Nested: cloneBoolPointer(in.Nested),
		USB: append([]string{}, in.USB...), WritableEnvFiles: cloneBoolPointer(in.WritableEnvFiles),
	}
}

func secretSourceFormFromFleet(in *fleet.SbxenvSecret) SbxenvSecretSourceForm {
	if in == nil {
		return SbxenvSecretSourceForm{}
	}
	return SbxenvSecretSourceForm{
		Ref: in.Ref, Command: in.Command, Value: in.Value,
		NoVerify: in.NoVerify, Refresh: in.Refresh, Backend: in.Backend, Snapshot: in.Snapshot,
	}
}

func lifecycleCommandsFromFleet(in []fleet.SbxenvLifecycleCommand) []SbxenvLifecycleCommandForm {
	out := make([]SbxenvLifecycleCommandForm, 0, len(in))
	for _, cmd := range in {
		out = append(out, SbxenvLifecycleCommandForm{
			Name: cmd.Name, Command: cmd.Command, Workdir: cmd.Workdir, Timeout: cmd.Timeout,
		})
	}
	return out
}

func sbxenvFromForm(form SbxenvForm) (*fleet.Sbxenv, error) {
	if err := validateSbxenvForm(form); err != nil {
		return nil, err
	}
	env := &fleet.Sbxenv{
		SchemaVersion: form.SchemaVersion,
		Name:          strings.TrimSpace(form.Name),
		Agent:         strings.TrimSpace(form.Agent),
	}
	if env.SchemaVersion == 0 {
		env.SchemaVersion = fleet.SbxenvSchemaVersion
	}
	if len(form.Entrypoint) > 0 || form.EntrypointPresent {
		values := append([]string{}, form.Entrypoint...)
		env.Entrypoint = &values
	}
	if len(form.Cmd) > 0 || form.CmdPresent {
		values := append([]string{}, form.Cmd...)
		env.Cmd = &values
	}
	if form.Workspace != nil {
		env.Workspace = &fleet.SbxenvWorkspace{Path: strings.TrimSpace(form.Workspace.Path), Clone: form.Workspace.Clone}
	}
	for _, ws := range form.AdditionalWorkspaces {
		path := strings.TrimSpace(ws.Path)
		if path == "" {
			continue
		}
		env.AdditionalWorkspaces = append(env.AdditionalWorkspaces, fleet.SbxenvAdditionalWorkspace{
			Path: path, Target: strings.TrimSpace(ws.Target), ReadOnly: ws.ReadOnly,
		})
	}
	for _, kit := range form.Kits {
		source := strings.TrimSpace(kit.Source)
		if source == "" {
			continue
		}
		args := mapToArgsMapSlice(kit.Args)
		if len(args) == 0 {
			env.Kits = append(env.Kits, source)
		} else {
			env.Kits = append(env.Kits, fleet.SbxenvKitEntry{Source: source, Args: args})
		}
	}
	if len(form.Args) > 0 {
		env.Args = map[string]fleet.SbxenvArg{}
		for _, row := range form.Args {
			name := strings.TrimSpace(row.Name)
			if name == "" {
				continue
			}
			arg := fleet.SbxenvArg{
				Description: strings.TrimSpace(row.Description),
				Required:    row.Required,
				Pattern:     strings.TrimSpace(row.Pattern),
				Enum:        cleanStrings(row.Enum),
			}
			if row.Default != nil {
				def := *row.Default
				arg.Default = &def
			}
			env.Args[name] = arg
		}
	}
	if len(form.Env) > 0 {
		env.Env = make(yaml.MapSlice, 0, len(form.Env))
		for _, row := range form.Env {
			key := strings.TrimSpace(row.Key)
			if key == "" {
				continue
			}
			env.Env = append(env.Env, yaml.MapItem{Key: key, Value: row.Value})
		}
	}
	if len(form.Mounts) > 0 {
		env.Mounts = map[string]string{}
		for _, row := range form.Mounts {
			target := strings.TrimSpace(row.Target)
			if target == "" {
				continue
			}
			env.Mounts[target] = strings.TrimSpace(row.HostPath)
		}
	}
	if form.SandboxOptions != nil && !sandboxOptionsEmpty(form.SandboxOptions) {
		env.SandboxOptions = &fleet.SbxenvSandboxOptions{
			Template:            strings.TrimSpace(form.SandboxOptions.Template),
			Memory:              strings.TrimSpace(form.SandboxOptions.Memory),
			CPUs:                form.SandboxOptions.CPUs,
			RootSize:            strings.TrimSpace(form.SandboxOptions.RootSize),
			DockerSize:          strings.TrimSpace(form.SandboxOptions.DockerSize),
			ClonedWorkspaceSize: strings.TrimSpace(form.SandboxOptions.ClonedWorkspaceSize),
			PullPolicy:          strings.TrimSpace(form.SandboxOptions.PullPolicy),
			Skills:              strings.TrimSpace(form.SandboxOptions.Skills),
			Display:             cloneBoolPointer(form.SandboxOptions.Display),
			GPU:                 cloneBoolPointer(form.SandboxOptions.GPU),
			Fuse:                cloneBoolPointer(form.SandboxOptions.Fuse),
			Nested:              cloneBoolPointer(form.SandboxOptions.Nested),
			USB:                 cleanStrings(form.SandboxOptions.USB),
			WritableEnvFiles:    cloneBoolPointer(form.SandboxOptions.WritableEnvFiles),
		}
	}
	if len(form.Secrets) > 0 {
		env.Secrets = map[string]fleet.SbxenvSecret{}
		for _, row := range form.Secrets {
			service := strings.TrimSpace(row.Service)
			if service == "" {
				continue
			}
			src := fleetSbxenvSecretFromForm(row.SbxenvSecretSourceForm)
			env.Secrets[service] = src
		}
	}
	if len(form.Bindings) > 0 {
		env.Bindings = map[string]fleet.SbxenvBinding{}
		for _, row := range form.Bindings {
			service := strings.TrimSpace(row.Service)
			if service == "" {
				continue
			}
			binding := fleet.SbxenvBinding{}
			if domains := cleanStrings(row.APIKeyDomains); len(domains) > 0 {
				binding.APIKey = &fleet.SbxenvBindingRule{Domains: domains}
			}
			if domains := cleanStrings(row.OAuthDomains); len(domains) > 0 {
				binding.OAuth = &fleet.SbxenvBindingRule{Domains: domains}
			}
			if binding.APIKey != nil || binding.OAuth != nil {
				env.Bindings[service] = binding
			}
		}
	}
	if len(form.Registries) > 0 {
		env.Registries = map[string]fleet.SbxenvRegistry{}
		for _, row := range form.Registries {
			host := strings.TrimSpace(row.Host)
			if host == "" {
				continue
			}
			secret := fleetSbxenvSecretFromForm(row.Secret)
			registry := fleet.SbxenvRegistry{Secret: &secret}
			if row.Username != nil {
				username := fleetSbxenvSecretFromForm(*row.Username)
				if !secretSourceEmpty(username) {
					registry.Username = &username
				}
			}
			env.Registries[host] = registry
		}
	}
	if form.MCP != nil && len(form.MCP.Servers) > 0 {
		mcp := &fleet.SbxenvMCP{Servers: make([]fleet.SbxenvMCPServer, 0, len(form.MCP.Servers))}
		for _, server := range form.MCP.Servers {
			name := strings.TrimSpace(server.Name)
			if name == "" {
				continue
			}
			mcp.Servers = append(mcp.Servers, fleet.SbxenvMCPServer{
				Name: name, URL: strings.TrimSpace(server.URL), Command: strings.TrimSpace(server.Command),
				Args: cleanStrings(server.Args),
			})
		}
		if len(mcp.Servers) > 0 {
			env.MCP = mcp
		}
	}
	for _, port := range form.Ports {
		if port.Sandbox == 0 && port.Host == 0 && port.Protocol == "" && port.HostIP == "" {
			continue
		}
		env.Ports = append(env.Ports, fleet.SbxenvPort{
			Sandbox: port.Sandbox, Host: port.Host, Protocol: strings.TrimSpace(port.Protocol), HostIP: strings.TrimSpace(port.HostIP),
		})
	}
	if form.Lifecycle != nil && !lifecycleEmpty(form.Lifecycle) {
		env.Lifecycle = &fleet.SbxenvLifecycle{
			Initialize: lifecycleCommandsFromForm(form.Lifecycle.Initialize),
			PostCreate: lifecycleCommandsFromForm(form.Lifecycle.PostCreate),
			PreRemove:  lifecycleCommandsFromForm(form.Lifecycle.PreRemove),
		}
	}
	return env, nil
}

func fleetSbxenvSecretFromForm(in SbxenvSecretSourceForm) fleet.SbxenvSecret {
	return fleet.SbxenvSecret{
		Ref: in.Ref, Command: in.Command, Value: in.Value,
		NoVerify: in.NoVerify, Refresh: in.Refresh, Backend: in.Backend, Snapshot: in.Snapshot,
	}
}

func mapToArgsMapSlice(rows []SbxenvArgValue) yaml.MapSlice {
	out := make(yaml.MapSlice, 0, len(rows))
	for _, row := range rows {
		name := strings.TrimSpace(row.Name)
		if name == "" {
			continue
		}
		out = append(out, yaml.MapItem{Key: name, Value: row.Value})
	}
	return out
}

func lifecycleCommandsFromForm(rows []SbxenvLifecycleCommandForm) []fleet.SbxenvLifecycleCommand {
	out := make([]fleet.SbxenvLifecycleCommand, 0, len(rows))
	for _, row := range rows {
		cmd := strings.TrimSpace(row.Command)
		if cmd == "" && strings.TrimSpace(row.Name) == "" {
			continue
		}
		out = append(out, fleet.SbxenvLifecycleCommand{
			Name: strings.TrimSpace(row.Name), Command: cmd,
			Workdir: strings.TrimSpace(row.Workdir), Timeout: strings.TrimSpace(row.Timeout),
		})
	}
	return out
}

func sandboxOptionsEmpty(o *SbxenvSandboxOptionsForm) bool {
	return o.Template == "" && o.Memory == "" && o.CPUs == 0 && o.RootSize == "" && o.DockerSize == "" &&
		o.ClonedWorkspaceSize == "" && o.PullPolicy == "" && o.Skills == "" &&
		o.Display == nil && o.GPU == nil && o.Fuse == nil && o.Nested == nil &&
		len(cleanStrings(o.USB)) == 0 && o.WritableEnvFiles == nil
}

func lifecycleEmpty(l *SbxenvLifecycleForm) bool {
	return len(lifecycleCommandsFromForm(l.Initialize)) == 0 &&
		len(lifecycleCommandsFromForm(l.PostCreate)) == 0 &&
		len(lifecycleCommandsFromForm(l.PreRemove)) == 0
}

func secretSourceEmpty(s fleet.SbxenvSecret) bool {
	return s.Ref == "" && s.Command == "" && s.Value == "" && !s.NoVerify && s.Refresh == "" && s.Backend == "" && !s.Snapshot
}

func validateSbxenvForm(form SbxenvForm) error {
	if form.SchemaVersion != 0 && form.SchemaVersion != fleet.SbxenvSchemaVersion {
		return fmt.Errorf("unsupported schemaVersion %d (must be %d)", form.SchemaVersion, fleet.SbxenvSchemaVersion)
	}
	if strings.TrimSpace(form.Agent) == "" {
		return errors.New("agent is required")
	}
	if form.Workspace != nil && strings.TrimSpace(form.Workspace.Path) == "" {
		return errors.New("workspace.path cannot be blank")
	}
	if len(form.AdditionalWorkspaces) > 0 && form.Workspace == nil {
		return errors.New("additionalWorkspaces requires workspace")
	}
	for _, ws := range form.AdditionalWorkspaces {
		if strings.TrimSpace(ws.Path) == "" {
			continue
		}
		if target := strings.TrimSpace(ws.Target); target != "" && (!strings.HasPrefix(target, "/") || strings.Contains(target, ":")) {
			return fmt.Errorf("additionalWorkspaces target %q must be an absolute container path without ':'", target)
		}
	}
	for _, arg := range form.Args {
		name := strings.TrimSpace(arg.Name)
		if name == "" {
			continue
		}
		if arg.Required && arg.Default != nil {
			return fmt.Errorf("args.%s: default and required are mutually exclusive", name)
		}
		if strings.TrimSpace(arg.Pattern) != "" && len(cleanStrings(arg.Enum)) > 0 {
			return fmt.Errorf("args.%s: pattern and enum are mutually exclusive", name)
		}
	}
	for _, port := range form.Ports {
		if port.Sandbox == 0 && port.Host == 0 && port.Protocol == "" && port.HostIP == "" {
			continue
		}
		if port.Sandbox < 1 || port.Sandbox > 65535 {
			return fmt.Errorf("port sandbox %d is out of range (1-65535)", port.Sandbox)
		}
		if port.Host < 0 || port.Host > 65535 {
			return fmt.Errorf("port host %d is out of range (0-65535)", port.Host)
		}
	}
	for _, secret := range form.Secrets {
		if strings.TrimSpace(secret.Service) == "" {
			continue
		}
		if countSecretSources(secret.SbxenvSecretSourceForm) != 1 {
			return fmt.Errorf("secrets.%s: exactly one of ref, command or value is required", secret.Service)
		}
	}
	for _, registry := range form.Registries {
		if strings.TrimSpace(registry.Host) == "" {
			continue
		}
		if countSecretSources(registry.Secret) != 1 {
			return fmt.Errorf("registries.%s.secret: exactly one of ref, command or value is required", registry.Host)
		}
	}
	if form.MCP != nil {
		for i, server := range form.MCP.Servers {
			if strings.TrimSpace(server.Name) == "" && strings.TrimSpace(server.URL) == "" && strings.TrimSpace(server.Command) == "" {
				continue
			}
			hasURL := strings.TrimSpace(server.URL) != ""
			hasCommand := strings.TrimSpace(server.Command) != ""
			if hasURL == hasCommand {
				return fmt.Errorf("mcp.servers[%d]: exactly one of url or command is required", i)
			}
		}
	}
	return nil
}

func countSecretSources(s SbxenvSecretSourceForm) int {
	count := 0
	if strings.TrimSpace(s.Ref) != "" {
		count++
	}
	if strings.TrimSpace(s.Command) != "" {
		count++
	}
	if s.Value != "" {
		count++
	}
	return count
}

// CreateSandboxFromSbxenv runs `sbx env create` for a saved sbxenv.yaml,
// records the sandbox config directory with the full document, and applies
// sandwarden's sidecar convergence.
func (a *App) CreateSandboxFromSbxenv(ctx context.Context, path string, envArgs []string, w io.Writer) error {
	filePath, _, err := resolveSbxenvFilePath(path)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		return err
	}
	env, err := parseSbxenvBytes(data)
	if err != nil {
		return fmt.Errorf("parse %s: %w", filePath, err)
	}
	if _, err := sbxenvFromForm(formFromSbxenv(env)); err != nil {
		return err
	}
	before, err := a.sandboxNameSet(ctx)
	if err != nil {
		return fmt.Errorf("list sandboxes before create: %w", err)
	}
	envArgs = cleanStrings(envArgs)
	if err := a.Sbx.EnvCreate(ctx, filePath, envArgs, w); err != nil {
		return err
	}
	a.Notify(TopicSandboxes)
	name := strings.TrimSpace(env.Name)
	after, listErr := a.Sbx.ListSandboxes(ctx)
	if listErr == nil {
		inAfter := false
		for _, s := range after {
			if s.Name == name && name != "" {
				inAfter = true
				break
			}
		}
		if !inAfter {
			name = a.findNewSandbox(ctx, before)
		}
	} else if name == "" {
		name = a.findNewSandbox(ctx, before)
	}
	if name == "" {
		err := errors.New("could not identify the new sandbox; its settings were not saved")
		fmt.Fprintf(w, "config: %v\n", err)
		return err
	}
	sidecar := fleet.SandboxApp{Sandbox: name}
	if opts := env.SandboxOptions; opts != nil {
		sidecar.Create = &fleet.SandboxCreate{
			CPUs: opts.CPUs, Memory: opts.Memory, Template: opts.Template, Skills: opts.Skills,
		}
	}
	if p := a.defaultProfileSlug(); p != "" {
		sidecar.Profiles = append(sidecar.Profiles, p)
	}
	for _, c := range a.Fleet.Caches() {
		if c.App.AutoAttaches() && c.App.IsEnabled() {
			sidecar.Caches = append(sidecar.Caches, c.Slug)
		}
	}
	var saved *fleet.Sandbox
	if err := a.withFleetLock(func() error {
		var err error
		saved, err = a.Fleet.UpsertSandboxFromSbxenv(name, env, sidecar)
		return err
	}); err != nil {
		fmt.Fprintf(w, "config: %v\n", err)
		return fmt.Errorf("config: %w", err)
	}
	if saved != nil {
		fmt.Fprintf(w, "config: saved %s\n", saved.Dir)
	}
	if err := a.Store.ClearAppliedForSandbox(ctx, name); err != nil {
		fmt.Fprintf(w, "clear applied rules: %v\n", err)
	}
	report, applyErr := a.Apply(ctx, name)
	if applyErr != nil {
		fmt.Fprintf(w, "apply: %v\n", applyErr)
		return fmt.Errorf("apply: %w", applyErr)
	}
	report.Print(w)
	return nil
}

func (a *App) StartCreateFromSbxenvJob(path string, envArgs []string, jobID string) string {
	return a.Jobs.Start(a.jobContext(), jobID, func(ctx context.Context, w io.Writer) error {
		return a.CreateSandboxFromSbxenv(ctx, path, envArgs, w)
	})
}

func sbxenvScalarString(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func cloneStringPointer(in *string) *string {
	if in == nil {
		return nil
	}
	out := *in
	return &out
}

func cloneBoolPointer(in *bool) *bool {
	if in == nil {
		return nil
	}
	out := *in
	return &out
}

func sortedKeys[V any](items map[string]V) []string {
	keys := make([]string, 0, len(items))
	for key := range items {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
