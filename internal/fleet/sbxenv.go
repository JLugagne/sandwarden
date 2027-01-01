package fleet

import (
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"
)

const (
	// sbxenvFile is the primary declarative sandbox file.
	sbxenvFile = "sbxenv.yaml"
	// SbxenvSchemaVersion is the only schemaVersion `sbx env` accepts.
	SbxenvSchemaVersion = 1
)

// Sbxenv is the sbxenv.yaml document. Field order is the document order, so
// marshaling stays deterministic; the legacy sandwarden-managed fields keep
// their original order while the full sbx schema follows.
type Sbxenv struct {
	SchemaVersion        int                         `yaml:"schemaVersion"`
	Name                 string                      `yaml:"name,omitempty"`
	Agent                string                      `yaml:"agent"`
	Kits                 []any                       `yaml:"kits,omitempty"`
	Workspace            *SbxenvWorkspace            `yaml:"workspace,omitempty"`
	AdditionalWorkspaces []SbxenvAdditionalWorkspace `yaml:"additionalWorkspaces,omitempty"`
	Env                  yaml.MapSlice               `yaml:"env,omitempty"`
	Ports                []SbxenvPort                `yaml:"ports,omitempty"`

	Args           map[string]SbxenvArg      `yaml:"args,omitempty"`
	Entrypoint     *[]string                 `yaml:"entrypoint,omitempty"`
	Cmd            *[]string                 `yaml:"cmd,omitempty"`
	Mounts         map[string]string         `yaml:"mounts,omitempty"`
	SandboxOptions *SbxenvSandboxOptions     `yaml:"sandboxOptions,omitempty"`
	Secrets        map[string]SbxenvSecret   `yaml:"secrets,omitempty"`
	Bindings       map[string]SbxenvBinding  `yaml:"bindings,omitempty"`
	Registries     map[string]SbxenvRegistry `yaml:"registries,omitempty"`
	MCP            *SbxenvMCP                `yaml:"mcp,omitempty"`
	Lifecycle      *SbxenvLifecycle          `yaml:"lifecycle,omitempty"`
}

// SbxenvArg declares an environment argument referenced as ${{ env.args.x }}.
type SbxenvArg struct {
	Description string   `yaml:"description,omitempty" json:"description,omitempty"`
	Default     *string  `yaml:"default,omitempty" json:"default,omitempty"`
	Required    bool     `yaml:"required,omitempty" json:"required,omitempty"`
	Pattern     string   `yaml:"pattern,omitempty" json:"pattern,omitempty"`
	Enum        []string `yaml:"enum,omitempty" json:"enum,omitempty"`
}

// SbxenvSandboxOptions carries the create-time knobs of an sbxenv document.
type SbxenvSandboxOptions struct {
	Template            string   `yaml:"template,omitempty" json:"template,omitempty"`
	Memory              string   `yaml:"memory,omitempty" json:"memory,omitempty"`
	CPUs                int      `yaml:"cpus,omitempty" json:"cpus,omitempty"`
	RootSize            string   `yaml:"rootSize,omitempty" json:"rootSize,omitempty"`
	DockerSize          string   `yaml:"dockerSize,omitempty" json:"dockerSize,omitempty"`
	ClonedWorkspaceSize string   `yaml:"clonedWorkspaceSize,omitempty" json:"clonedWorkspaceSize,omitempty"`
	PullPolicy          string   `yaml:"pullPolicy,omitempty" json:"pullPolicy,omitempty"`
	Skills              string   `yaml:"skills,omitempty" json:"skills,omitempty"`
	Display             *bool    `yaml:"display,omitempty" json:"display,omitempty"`
	GPU                 *bool    `yaml:"gpu,omitempty" json:"gpu,omitempty"`
	Fuse                *bool    `yaml:"fuse,omitempty" json:"fuse,omitempty"`
	Nested              *bool    `yaml:"nested,omitempty" json:"nested,omitempty"`
	USB                 []string `yaml:"usb,omitempty" json:"usb,omitempty"`
	WritableEnvFiles    *bool    `yaml:"writableEnvFiles,omitempty" json:"writableEnvFiles,omitempty"`
}

// SbxenvSecret is one sandbox-scoped credential source.
type SbxenvSecret struct {
	Ref      string `yaml:"ref,omitempty" json:"ref,omitempty"`
	Command  string `yaml:"command,omitempty" json:"command,omitempty"`
	Value    string `yaml:"value,omitempty" json:"value,omitempty"`
	NoVerify bool   `yaml:"noVerify,omitempty" json:"noVerify,omitempty"`
	Refresh  string `yaml:"refresh,omitempty" json:"refresh,omitempty"`
	Backend  string `yaml:"backend,omitempty" json:"backend,omitempty"`
	Snapshot bool   `yaml:"snapshot,omitempty" json:"snapshot,omitempty"`
}

// SbxenvBinding approves credential mechanisms and their domains per service.
type SbxenvBinding struct {
	APIKey *SbxenvBindingRule `yaml:"apiKey,omitempty" json:"apiKey,omitempty"`
	OAuth  *SbxenvBindingRule `yaml:"oauth,omitempty" json:"oauth,omitempty"`
}

// SbxenvBindingRule lists the domains a binding may use.
type SbxenvBindingRule struct {
	Domains []string `yaml:"domains,omitempty" json:"domains,omitempty"`
}

// SbxenvRegistry holds the pull credential for one registry host.
type SbxenvRegistry struct {
	Secret   *SbxenvSecret `yaml:"secret,omitempty" json:"secret,omitempty"`
	Username *SbxenvSecret `yaml:"username,omitempty" json:"username,omitempty"`
}

// SbxenvMCP lists MCP server registrations.
type SbxenvMCP struct {
	Servers []SbxenvMCPServer `yaml:"servers,omitempty" json:"servers,omitempty"`
}

// SbxenvMCPServer is one URL or stdio MCP server.
type SbxenvMCPServer struct {
	Name    string   `yaml:"name" json:"name"`
	URL     string   `yaml:"url,omitempty" json:"url,omitempty"`
	Command string   `yaml:"command,omitempty" json:"command,omitempty"`
	Args    []string `yaml:"args,omitempty" json:"args,omitempty"`
}

// SbxenvLifecycle lists host-side lifecycle commands by phase.
type SbxenvLifecycle struct {
	Initialize []SbxenvLifecycleCommand `yaml:"initialize,omitempty" json:"initialize,omitempty"`
	PostCreate []SbxenvLifecycleCommand `yaml:"postCreate,omitempty" json:"postCreate,omitempty"`
	PreRemove  []SbxenvLifecycleCommand `yaml:"preRemove,omitempty" json:"preRemove,omitempty"`
}

// SbxenvLifecycleCommand is one host command run by a lifecycle phase.
type SbxenvLifecycleCommand struct {
	Name    string `yaml:"name,omitempty" json:"name,omitempty"`
	Command string `yaml:"command" json:"command"`
	Workdir string `yaml:"workdir,omitempty" json:"workdir,omitempty"`
	Timeout string `yaml:"timeout,omitempty" json:"timeout,omitempty"`
}

// SbxenvKitEntry is the mapping form of a kits: entry, carrying the arguments
// that kit declares. A kit without arguments is emitted as a bare string.
type SbxenvKitEntry struct {
	Source string        `yaml:"source" json:"source"`
	Args   yaml.MapSlice `yaml:"args,omitempty" json:"-"`
}

// SbxenvWorkspace is the single read-write workspace sbxenv mounts, cloned
// into the sandbox when Clone is set.
type SbxenvWorkspace struct {
	Path  string `yaml:"path" json:"path"`
	Clone bool   `yaml:"clone,omitempty" json:"clone,omitempty"`
}

// UnmarshalYAML accepts both the path-string shorthand and the mapping form.
func (w *SbxenvWorkspace) UnmarshalYAML(unmarshal func(any) error) error {
	var path string
	if err := unmarshal(&path); err == nil {
		w.Path = path
		w.Clone = false
		return nil
	}
	type plain SbxenvWorkspace
	var parsed plain
	if err := unmarshal(&parsed); err != nil {
		return err
	}
	*w = SbxenvWorkspace(parsed)
	return nil
}

// SbxenvAdditionalWorkspace is one extra workspace beyond the primary one.
type SbxenvAdditionalWorkspace struct {
	Path     string `yaml:"path" json:"path"`
	Target   string `yaml:"target,omitempty" json:"target,omitempty"`
	ReadOnly bool   `yaml:"readOnly,omitempty" json:"readOnly,omitempty"`
}

// SbxenvPort is one published port. An omitted Host asks sbxenv for an
// ephemeral host port, as `sbx create -p SANDBOX_PORT` does.
type SbxenvPort struct {
	Sandbox  int    `yaml:"sandbox" json:"sandbox"`
	Host     int    `yaml:"host,omitempty" json:"host,omitempty"`
	Protocol string `yaml:"protocol,omitempty" json:"protocol,omitempty"`
	HostIP   string `yaml:"hostIP,omitempty" json:"hostIP,omitempty"`
}

// Clone returns a deep copy of the Sbxenv document.
func (e *Sbxenv) Clone() *Sbxenv {
	if e == nil {
		return nil
	}
	c := *e
	if len(e.Kits) > 0 {
		c.Kits = make([]any, len(e.Kits))
		for i, k := range e.Kits {
			c.Kits[i] = cloneAny(k)
		}
	}
	if e.Workspace != nil {
		w := *e.Workspace
		c.Workspace = &w
	}
	if len(e.AdditionalWorkspaces) > 0 {
		c.AdditionalWorkspaces = append([]SbxenvAdditionalWorkspace(nil), e.AdditionalWorkspaces...)
	}
	if len(e.Env) > 0 {
		c.Env = cloneMapSlice(e.Env)
	}
	if len(e.Ports) > 0 {
		c.Ports = append([]SbxenvPort(nil), e.Ports...)
	}
	c.Args = cloneSbxenvArgs(e.Args)
	c.Entrypoint = cloneStringSlicePtr(e.Entrypoint)
	c.Cmd = cloneStringSlicePtr(e.Cmd)
	if len(e.Mounts) > 0 {
		c.Mounts = make(map[string]string, len(e.Mounts))
		for k, v := range e.Mounts {
			c.Mounts[k] = v
		}
	}
	if e.SandboxOptions != nil {
		c.SandboxOptions = cloneSbxenvSandboxOptions(e.SandboxOptions)
	}
	if len(e.Secrets) > 0 {
		c.Secrets = make(map[string]SbxenvSecret, len(e.Secrets))
		for k, v := range e.Secrets {
			c.Secrets[k] = v
		}
	}
	if len(e.Bindings) > 0 {
		c.Bindings = make(map[string]SbxenvBinding, len(e.Bindings))
		for k, v := range e.Bindings {
			c.Bindings[k] = cloneSbxenvBinding(v)
		}
	}
	if len(e.Registries) > 0 {
		c.Registries = make(map[string]SbxenvRegistry, len(e.Registries))
		for k, v := range e.Registries {
			c.Registries[k] = cloneSbxenvRegistry(v)
		}
	}
	if e.MCP != nil {
		mcp := SbxenvMCP{Servers: make([]SbxenvMCPServer, len(e.MCP.Servers))}
		for i, s := range e.MCP.Servers {
			mcp.Servers[i] = SbxenvMCPServer{Name: s.Name, URL: s.URL, Command: s.Command, Args: append([]string(nil), s.Args...)}
		}
		c.MCP = &mcp
	}
	if e.Lifecycle != nil {
		l := SbxenvLifecycle{
			Initialize: append([]SbxenvLifecycleCommand(nil), e.Lifecycle.Initialize...),
			PostCreate: append([]SbxenvLifecycleCommand(nil), e.Lifecycle.PostCreate...),
			PreRemove:  append([]SbxenvLifecycleCommand(nil), e.Lifecycle.PreRemove...),
		}
		c.Lifecycle = &l
	}
	return &c
}

func cloneStringSlicePtr(in *[]string) *[]string {
	if in == nil {
		return nil
	}
	out := append([]string(nil), (*in)...)
	return &out
}

func cloneSbxenvArgs(in map[string]SbxenvArg) map[string]SbxenvArg {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]SbxenvArg, len(in))
	for k, v := range in {
		if v.Default != nil {
			def := *v.Default
			v.Default = &def
		}
		v.Enum = append([]string(nil), v.Enum...)
		out[k] = v
	}
	return out
}

func cloneSbxenvSandboxOptions(in *SbxenvSandboxOptions) *SbxenvSandboxOptions {
	if in == nil {
		return nil
	}
	out := *in
	out.Display = cloneBoolPtr(in.Display)
	out.GPU = cloneBoolPtr(in.GPU)
	out.Fuse = cloneBoolPtr(in.Fuse)
	out.Nested = cloneBoolPtr(in.Nested)
	out.WritableEnvFiles = cloneBoolPtr(in.WritableEnvFiles)
	out.USB = append([]string(nil), in.USB...)
	return &out
}

func cloneBoolPtr(in *bool) *bool {
	if in == nil {
		return nil
	}
	v := *in
	return &v
}

func cloneSbxenvBinding(in SbxenvBinding) SbxenvBinding {
	out := in
	if in.APIKey != nil {
		out.APIKey = &SbxenvBindingRule{Domains: append([]string(nil), in.APIKey.Domains...)}
	}
	if in.OAuth != nil {
		out.OAuth = &SbxenvBindingRule{Domains: append([]string(nil), in.OAuth.Domains...)}
	}
	return out
}

func cloneSbxenvSecret(in *SbxenvSecret) *SbxenvSecret {
	if in == nil {
		return nil
	}
	out := *in
	return &out
}

func cloneSbxenvRegistry(in SbxenvRegistry) SbxenvRegistry {
	return SbxenvRegistry{Secret: cloneSbxenvSecret(in.Secret), Username: cloneSbxenvSecret(in.Username)}
}

// PreserveSbxenvExtras copies the sbxenv fields sandwarden does not manage
// from src into dst, so rewriting a config never drops the full sbx schema.
func PreserveSbxenvExtras(dst, src *Sbxenv) {
	if dst == nil || src == nil {
		return
	}
	if len(src.Args) > 0 {
		dst.Args = cloneSbxenvArgs(src.Args)
	}
	if src.Entrypoint != nil {
		dst.Entrypoint = cloneStringSlicePtr(src.Entrypoint)
	}
	if src.Cmd != nil {
		dst.Cmd = cloneStringSlicePtr(src.Cmd)
	}
	if len(src.Mounts) > 0 {
		dst.Mounts = make(map[string]string, len(src.Mounts))
		for k, v := range src.Mounts {
			dst.Mounts[k] = v
		}
	}
	if src.SandboxOptions != nil {
		dst.SandboxOptions = cloneSbxenvSandboxOptions(src.SandboxOptions)
	}
	if len(src.Secrets) > 0 {
		dst.Secrets = make(map[string]SbxenvSecret, len(src.Secrets))
		for k, v := range src.Secrets {
			dst.Secrets[k] = v
		}
	}
	if len(src.Bindings) > 0 {
		dst.Bindings = make(map[string]SbxenvBinding, len(src.Bindings))
		for k, v := range src.Bindings {
			dst.Bindings[k] = cloneSbxenvBinding(v)
		}
	}
	if len(src.Registries) > 0 {
		dst.Registries = make(map[string]SbxenvRegistry, len(src.Registries))
		for k, v := range src.Registries {
			dst.Registries[k] = cloneSbxenvRegistry(v)
		}
	}
	if src.MCP != nil {
		mcp := SbxenvMCP{Servers: make([]SbxenvMCPServer, len(src.MCP.Servers))}
		for i, s := range src.MCP.Servers {
			mcp.Servers[i] = SbxenvMCPServer{Name: s.Name, URL: s.URL, Command: s.Command, Args: append([]string(nil), s.Args...)}
		}
		dst.MCP = &mcp
	}
	if src.Lifecycle != nil {
		l := SbxenvLifecycle{
			Initialize: append([]SbxenvLifecycleCommand(nil), src.Lifecycle.Initialize...),
			PostCreate: append([]SbxenvLifecycleCommand(nil), src.Lifecycle.PostCreate...),
			PreRemove:  append([]SbxenvLifecycleCommand(nil), src.Lifecycle.PreRemove...),
		}
		dst.Lifecycle = &l
	}
}

// sbxenvKitArgValue is one resolved argument of a kit. scoped records whether
// it names its kit, because a scoped value wins over a bare one for the same
// key regardless of declaration order.
type sbxenvKitArgValue struct {
	value  string
	scoped bool
}

// sbxenvProtocols are the protocols `sbx env` accepts in a port binding.
var sbxenvProtocols = map[string]bool{
	"tcp": true, "tcp4": true, "tcp6": true,
	"udp": true, "udp4": true, "udp6": true,
}

// BuildSbxenv converts a sandbox's name, spec and sidecar into an Sbxenv
// document plus a report of fields sbxenv.yaml cannot express.
func BuildSbxenv(name string, spec Spec, app SandboxApp) (Sbxenv, []string) {
	var report []string
	doc := Sbxenv{
		SchemaVersion: SbxenvSchemaVersion,
		Agent:         strings.TrimSpace(spec.Agent()),
	}
	trimmedName := strings.TrimSpace(name)
	if SbxenvNameOK(trimmedName) {
		doc.Name = trimmedName
	} else {
		report = append(report, fmt.Sprintf("name %q cannot be expressed in sbxenv.yaml (sbxenv names match ^[a-zA-Z0-9][a-zA-Z0-9.-]+$, need at least two characters and cannot be \"default\")", trimmedName))
	}
	if c := app.Create; c != nil {
		doc.Kits = sbxenvKits(c, &report)
		doc.Workspace, doc.AdditionalWorkspaces = sbxenvWorkspacesFrom(c, &report)
		doc.Ports = sbxenvPortsFrom(c.Publish, &report)
	}
	doc.Env = sbxenvEnv(spec, &report)
	return doc, report
}

// ApplySbxenvToSandbox hydrates sb.Spec and sb.App from sb.Sbxenv when loaded
// from sbxenv.yaml, preserving any delta fields stored in sandwarden.yaml.
func ApplySbxenvToSandbox(sb *Sandbox) {
	if sb == nil || sb.Sbxenv == nil {
		return
	}
	env := sb.Sbxenv
	if sb.Spec.SchemaVersion == "" {
		sb.Spec.SchemaVersion = "2"
	}
	if sb.Spec.Kind == "" {
		sb.Spec.Kind = "mixin"
	}
	if sb.Spec.Name == "" {
		sb.Spec.Name = sb.Slug
	}
	if strings.TrimSpace(sb.App.Sandbox) == "" {
		switch {
		case strings.TrimSpace(env.Name) != "":
			sb.App.Sandbox = strings.TrimSpace(env.Name)
		case strings.TrimSpace(sb.Spec.DisplayName) != "":
			sb.App.Sandbox = strings.TrimSpace(sb.Spec.DisplayName)
		default:
			sb.App.Sandbox = sb.Slug
		}
	}
	if agent := strings.TrimSpace(env.Agent); agent != "" {
		if sb.Spec.Requires == nil {
			sb.Spec.Requires = &SpecRequires{}
		}
		sb.Spec.Requires.Agent = agent
	}
	if len(env.Env) > 0 {
		if sb.Spec.Environment == nil {
			sb.Spec.Environment = &SpecEnv{}
		}
		if sb.Spec.Environment.Variables == nil {
			sb.Spec.Environment.Variables = make(map[string]string, len(env.Env))
		}
		for _, item := range env.Env {
			key := yamlScalarString(item.Key)
			sb.Spec.Environment.Variables[key] = yamlScalarString(item.Value)
		}
	}
	hasCreateFields := env.Workspace != nil || len(env.AdditionalWorkspaces) > 0 || len(env.Kits) > 0 || len(env.Ports) > 0
	if hasCreateFields && sb.App.Create == nil {
		sb.App.Create = &SandboxCreate{}
	}
	if sb.App.Create == nil {
		return
	}
	hasWritable := false
	for _, raw := range sb.App.Create.Workspaces {
		if _, _, ro := sbxenvSplitWorkspace(raw); !ro {
			hasWritable = true
			break
		}
	}
	var workspaces []string
	if env.Workspace != nil && strings.TrimSpace(env.Workspace.Path) != "" {
		primaryPath := strings.TrimSpace(env.Workspace.Path)
		// Preserve a custom mount target on the primary workspace from sandwarden.yaml,
		// since sbxenv.yaml's workspace block cannot express target.
		if len(sb.App.Create.Workspaces) > 0 {
			origPath, origTarget, origRO := sbxenvSplitWorkspace(sb.App.Create.Workspaces[0])
			if !origRO && origPath == primaryPath && origTarget != "" {
				primaryPath += ":" + origTarget
			}
		}
		workspaces = append(workspaces, primaryPath)
	}
	if env.Workspace != nil {
		sb.App.Create.Clone = env.Workspace.Clone
	} else if hasWritable {
		// Clearing the workspace in sbxenv.yaml also clears clone; when
		// sandwarden.yaml had no writable workspace, clone: true could not be
		// expressed in sbxenv.yaml and is preserved from the sidecar.
		sb.App.Create.Clone = false
	}
	for _, ws := range env.AdditionalWorkspaces {
		p := strings.TrimSpace(ws.Path)
		if p == "" {
			continue
		}
		if t := strings.TrimSpace(ws.Target); t != "" {
			p += ":" + t
		}
		if ws.ReadOnly {
			p += ":ro"
		}
		workspaces = append(workspaces, p)
	}
	// Preserve read-only workspace entries stored only in sandwarden.yaml.
	for _, raw := range sb.App.Create.Workspaces {
		if _, _, ro := sbxenvSplitWorkspace(raw); ro {
			workspaces = append(workspaces, strings.TrimSpace(raw))
		}
	}
	sb.App.Create.Workspaces = workspaces

	var kits []string
	var kitArgs []string
	matchedRefs := make([]string, 0, len(env.Kits))
	for _, raw := range env.Kits {
		src, args := extractSbxenvKit(raw)
		if src == "" {
			continue
		}
		kits = append(kits, src)
		matchedRefs = append(matchedRefs, src)
		kitName := SbxenvKitName(src)
		for _, item := range args {
			key := yamlScalarString(item.Key)
			val := yamlScalarString(item.Value)
			if kitName != "" {
				kitArgs = append(kitArgs, kitName+"."+key+"="+val)
			} else {
				kitArgs = append(kitArgs, key+"="+val)
			}
		}
	}
	// Preserve kitArgs that sbxenv.yaml cannot represent: scoped args whose
	// selector does not match any kit in sbxenv.yaml, and bare args when
	// sbxenv.yaml lists no kits at all.
	for _, raw := range sb.App.Create.KitArgs {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		left, _, ok := strings.Cut(raw, "=")
		if !ok {
			continue
		}
		selector, _, scoped := sbxenvSplitKitArg(strings.TrimSpace(left), matchedRefs)
		if (scoped && sbxenvMatchKit(matchedRefs, selector) < 0) || (!scoped && len(matchedRefs) == 0) {
			kitArgs = append(kitArgs, raw)
		}
	}
	sb.App.Create.Kits = kits
	sb.App.Create.KitArgs = kitArgs

	var publish []string
	for _, p := range env.Ports {
		publish = append(publish, formatSbxenvPort(p))
	}
	// Preserve host-IP-bound publish entries stored only in sandwarden.yaml.
	for _, raw := range sb.App.Create.Publish {
		if _, err := ParseSbxenvPort(raw); err != nil {
			publish = append(publish, strings.TrimSpace(raw))
		}
	}
	sb.App.Create.Publish = publish
}

func yamlScalarString(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

// extractSbxenvKit reads a kits: list item decoded from YAML.
func extractSbxenvKit(raw any) (string, yaml.MapSlice) {
	switch v := raw.(type) {
	case string:
		return strings.TrimSpace(v), nil
	case SbxenvKitEntry:
		return strings.TrimSpace(v.Source), v.Args
	case *SbxenvKitEntry:
		if v == nil {
			return "", nil
		}
		return strings.TrimSpace(v.Source), v.Args
	case map[string]any:
		src, _ := v["source"].(string)
		var args yaml.MapSlice
		switch rawArgs := v["args"].(type) {
		case map[string]any:
			for k, val := range rawArgs {
				args = append(args, yaml.MapItem{Key: k, Value: val})
			}
			args = sortMapSlice(args)
		case yaml.MapSlice:
			args = sortMapSlice(rawArgs)
		}
		return strings.TrimSpace(src), args
	case yaml.MapSlice:
		var src string
		var args yaml.MapSlice
		for _, item := range v {
			switch yamlScalarString(item.Key) {
			case "source":
				src = strings.TrimSpace(yamlScalarString(item.Value))
			case "args":
				switch rawArgs := item.Value.(type) {
				case map[string]any:
					for k, val := range rawArgs {
						args = append(args, yaml.MapItem{Key: k, Value: val})
					}
					args = sortMapSlice(args)
				case yaml.MapSlice:
					args = sortMapSlice(rawArgs)
				}
			}
		}
		return src, args
	default:
		return "", nil
	}
}

// formatSbxenvPort renders a port binding in `sbx create -p` syntax.
func formatSbxenvPort(p SbxenvPort) string {
	var s string
	if p.Host > 0 {
		s = strconv.Itoa(p.Host) + ":" + strconv.Itoa(p.Sandbox)
	} else {
		s = strconv.Itoa(p.Sandbox)
	}
	if p.Protocol != "" {
		s += "/" + p.Protocol
	}
	return s
}

// SbxenvNameOK mirrors the name rule `sbx env` enforces.
func SbxenvNameOK(name string) bool {
	if len(name) < 2 || name == "default" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case (c == '.' || c == '-') && i > 0:
		default:
			return false
		}
	}
	return true
}

// sbxenvWorkspacesFrom maps create.workspaces onto the single read-write
// workspace sbxenv supports, carrying create.clone over as workspace.clone,
// and returns the remaining writable entries as additionalWorkspaces (with
// their custom mount target when one is set). Read-only entries are reported
// and dropped.
func sbxenvWorkspacesFrom(c *SandboxCreate, report *[]string) (*SbxenvWorkspace, []SbxenvAdditionalWorkspace) {
	type entry struct {
		index    int
		path     string
		target   string
		readOnly bool
	}
	var writable []entry
	for i, raw := range c.Workspaces {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		parsed := entry{index: i}
		parsed.path, parsed.target, parsed.readOnly = sbxenvSplitWorkspace(raw)
		if parsed.readOnly {
			sbxenvUnsupported(report, fmt.Sprintf("create.workspaces[%d] (%s)", i, raw), "sbxenv mounts one read-write workspace")
			continue
		}
		if parsed.path != "" && !filepath.IsAbs(parsed.path) {
			*report = append(*report, fmt.Sprintf("create.workspaces[%d] (%s): sbxenv resolves a relative workspace path against the sbxenv.yaml file", i, parsed.path))
		}
		writable = append(writable, parsed)
	}
	if len(writable) == 0 {
		if c.Clone {
			sbxenvUnsupported(report, "create.clone", "workspace.clone needs a workspace path")
		}
		return nil, nil
	}
	primary := writable[0]
	if primary.target != "" {
		sbxenvUnsupported(report, fmt.Sprintf("create.workspaces[%d].target", primary.index), primary.target)
	}
	workspace := &SbxenvWorkspace{Path: primary.path, Clone: c.Clone}
	var additional []SbxenvAdditionalWorkspace
	for i, item := range writable {
		if i == 0 {
			continue
		}
		additional = append(additional, SbxenvAdditionalWorkspace{Path: item.path, Target: item.target})
	}
	return workspace, additional
}

// ParseWorkspaceEntry separates a PATH[:TARGET][:ro] workspace entry into its
// host path, optional container target and read-only marker.
func ParseWorkspaceEntry(raw string) (path, target string, readOnly bool) {
	return sbxenvSplitWorkspace(raw)
}

// sbxenvSplitWorkspace separates a PATH[:TARGET][:ro] workspace entry into its
// host path, optional container target and read-only marker.
func sbxenvSplitWorkspace(raw string) (string, string, bool) {
	value := strings.TrimSpace(raw)
	readOnly := false
	if strings.HasSuffix(value, ":ro") {
		readOnly = true
		value = strings.TrimSpace(strings.TrimSuffix(value, ":ro"))
	}
	searchFrom := 0
	if hasWindowsDrivePrefix(value) {
		searchFrom = 2
	}
	path, target := value, ""
	if idx := strings.IndexByte(value[searchFrom:], ':'); idx >= 0 {
		split := searchFrom + idx
		path = strings.TrimSpace(value[:split])
		target = strings.TrimSpace(value[split+1:])
	}
	return path, target, readOnly
}

func hasWindowsDrivePrefix(s string) bool {
	if len(s) < 3 || s[1] != ':' {
		return false
	}
	if !((s[0] >= 'a' && s[0] <= 'z') || (s[0] >= 'A' && s[0] <= 'Z')) {
		return false
	}
	return s[2] == '\\' || s[2] == '/'
}

// sbxenvKits maps create.kits and create.kitArgs onto the sbxenv kits list. A
// kit without arguments stays a bare reference; one with arguments becomes a
// mapping carrying its args mapping. A bare name=value kit argument applies to
// every kit, while kit.name=value selects the kit whose reference (or last path
// segment) matches kit.
func sbxenvKits(c *SandboxCreate, report *[]string) []any {
	var refs []string
	for _, s := range c.Kits {
		if s = strings.TrimSpace(s); s != "" {
			refs = append(refs, s)
		}
	}
	entries := make([]SbxenvKitEntry, len(refs))
	argsByIndex := make([]map[string]sbxenvKitArgValue, len(refs))
	for i := range argsByIndex {
		argsByIndex[i] = map[string]sbxenvKitArgValue{}
	}
	for i, ref := range refs {
		entries[i] = SbxenvKitEntry{Source: ref}
		if sbxenvRelativeSource(ref) {
			*report = append(*report, fmt.Sprintf("create.kits[%d] (%s): sbxenv resolves a relative kit source against the sbxenv.yaml file", i, ref))
		}
	}
	setArg := func(argIndex, kitIndex int, name, value string, scoped bool) {
		current, exists := argsByIndex[kitIndex][name]
		if exists {
			*report = append(*report, fmt.Sprintf("create.kitArgs[%d]: argument %s for kit %s overrides an earlier value", argIndex, name, refs[kitIndex]))
			if current.scoped && !scoped {
				return
			}
		}
		argsByIndex[kitIndex][name] = sbxenvKitArgValue{value: value, scoped: scoped}
	}
	for i, raw := range c.KitArgs {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		left, value, ok := strings.Cut(raw, "=")
		if !ok {
			sbxenvUnsupported(report, fmt.Sprintf("create.kitArgs[%d] (%s)", i, raw), "a kit argument must be name=value")
			continue
		}
		selector, name, scoped := sbxenvSplitKitArg(strings.TrimSpace(left), refs)
		if name == "" {
			sbxenvUnsupported(report, fmt.Sprintf("create.kitArgs[%d] (%s)", i, raw), "the argument name is empty")
			continue
		}
		if !scoped {
			if len(refs) == 0 {
				sbxenvUnsupported(report, fmt.Sprintf("create.kitArgs[%d] (%s)", i, raw), "no kit to apply the argument to")
				continue
			}
			for j := range entries {
				setArg(i, j, name, value, false)
			}
			continue
		}
		index := sbxenvMatchKit(refs, selector)
		if index < 0 {
			sbxenvUnsupported(report, fmt.Sprintf("create.kitArgs[%d] (%s)", i, raw), fmt.Sprintf("no kit matching %q", selector))
			continue
		}
		setArg(i, index, name, value, true)
	}
	out := make([]any, len(entries))
	for i := range entries {
		if len(argsByIndex[i]) == 0 {
			out[i] = entries[i].Source
			continue
		}
		items := make(yaml.MapSlice, 0, len(argsByIndex[i]))
		for name, arg := range argsByIndex[i] {
			items = append(items, yaml.MapItem{Key: name, Value: arg.value})
		}
		entries[i].Args = sortMapSlice(items)
		out[i] = entries[i]
	}
	return out
}

func sbxenvSplitKitArg(left string, refs []string) (selector, name string, scoped bool) {
	bestLen := -1
	for _, ref := range refs {
		for _, candidate := range []string{ref, SbxenvKitName(ref)} {
			if candidate == "" {
				continue
			}
			prefix := candidate + "."
			if strings.HasPrefix(left, prefix) && len(candidate) > bestLen {
				bestLen = len(candidate)
				selector = candidate
				name = left[len(prefix):]
				scoped = true
			}
		}
	}
	if scoped {
		return selector, name, true
	}
	if idx := strings.Index(left, "."); idx > 0 {
		return left[:idx], left[idx+1:], true
	}
	return "", left, false
}

func sbxenvMatchKit(refs []string, selector string) int {
	for i, ref := range refs {
		if ref == selector {
			return i
		}
	}
	for i, ref := range refs {
		if SbxenvKitName(ref) == selector {
			return i
		}
	}
	return -1
}

// SbxenvKitName derives the name sbx uses to scope a kit argument: the last
// path or URL segment, without a .git/.zip suffix or an OCI tag.
func SbxenvKitName(ref string) string {
	value := strings.TrimSpace(ref)
	if strings.HasPrefix(value, "git+") {
		value = strings.TrimPrefix(value, "git+")
		target, fragment, _ := strings.Cut(value, "#")
		for _, param := range strings.Split(fragment, "&") {
			if dir, ok := strings.CutPrefix(param, "dir="); ok {
				value = dir
				return sbxenvLastSegment(value)
			}
		}
		value = target
	}
	return sbxenvLastSegment(value)
}

func sbxenvLastSegment(value string) string {
	value = strings.TrimRight(value, "/")
	if i := strings.LastIndexByte(value, '/'); i >= 0 {
		value = value[i+1:]
	}
	value = strings.TrimSuffix(value, ".git")
	value = strings.TrimSuffix(value, ".zip")
	if i := strings.LastIndexByte(value, ':'); i >= 0 {
		value = value[:i]
	}
	return value
}

func sortMapSlice(items yaml.MapSlice) yaml.MapSlice {
	out := append(yaml.MapSlice(nil), items...)
	sort.SliceStable(out, func(i, j int) bool {
		return yamlScalarString(out[i].Key) < yamlScalarString(out[j].Key)
	})
	return out
}

func sbxenvEnv(spec Spec, report *[]string) yaml.MapSlice {
	vars := spec.Env()
	if len(vars) == 0 {
		return nil
	}
	keys := make([]string, 0, len(vars))
	for key := range vars {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	env := make(yaml.MapSlice, 0, len(keys))
	for _, key := range keys {
		if vars[key] == "" {
			sbxenvUnsupported(report, fmt.Sprintf("environment.variables[%s]", key), "a bare key takes its value from the host environment")
			continue
		}
		env = append(env, yaml.MapItem{Key: key, Value: vars[key]})
	}
	if len(env) == 0 {
		return nil
	}
	return env
}

func sbxenvPortsFrom(publish []string, report *[]string) []SbxenvPort {
	var ports []SbxenvPort
	for i, raw := range publish {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		port, err := ParseSbxenvPort(raw)
		if err != nil {
			sbxenvUnsupported(report, fmt.Sprintf("create.publish[%d] (%s)", i, raw), err.Error())
			continue
		}
		ports = append(ports, port)
	}
	return ports
}

// ParseSbxenvPort reads one `[[HOST_IP:]HOST_PORT:]SANDBOX_PORT[/PROTOCOL]`
// value, the syntax `sbx create -p` accepts.
func ParseSbxenvPort(raw string) (SbxenvPort, error) {
	spec := strings.TrimSpace(raw)
	protocol := ""
	if slash := strings.LastIndex(spec, "/"); slash >= 0 {
		protocol = strings.ToLower(strings.TrimSpace(spec[slash+1:]))
		spec = strings.TrimSpace(spec[:slash])
		if !sbxenvProtocols[protocol] {
			return SbxenvPort{}, fmt.Errorf("unsupported protocol %q", protocol)
		}
	}
	parts := strings.Split(spec, ":")
	if len(parts) > 2 {
		return SbxenvPort{}, errors.New("a host IP binding cannot be expressed")
	}
	var host, sandbox int
	var err error
	switch len(parts) {
	case 1:
		sandbox, err = sbxenvPortNumber(parts[0], "sandbox")
	case 2:
		host, err = sbxenvPortNumber(parts[0], "host")
		if err == nil {
			sandbox, err = sbxenvPortNumber(parts[1], "sandbox")
		}
	default:
		return SbxenvPort{}, errors.New("empty port")
	}
	if err != nil {
		return SbxenvPort{}, err
	}
	return SbxenvPort{Sandbox: sandbox, Host: host, Protocol: protocol}, nil
}

func sbxenvPortNumber(raw, kind string) (int, error) {
	value := strings.TrimSpace(raw)
	n, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("invalid %s port %q", kind, value)
	}
	if n < 1 || n > 65535 {
		return 0, fmt.Errorf("%s port %d out of range (1-65535)", kind, n)
	}
	return n, nil
}

func sbxenvUnsupported(report *[]string, field, detail string) {
	line := field + " cannot be expressed in sbxenv.yaml"
	if detail != "" {
		line += " (" + detail + ")"
	}
	*report = append(*report, line)
}

func sbxenvRelativeSource(source string) bool {
	return strings.HasPrefix(source, "./") || strings.HasPrefix(source, "../") ||
		source == "." || source == ".." || strings.HasSuffix(source, ".zip")
}

// hasLegacySpecFields reports whether spec carries kit-only fields that
// sbxenv.yaml cannot represent and therefore still need spec.yaml on disk.
func hasLegacySpecFields(spec Spec) bool {
	if spec.Description != "" || spec.SourceURL != "" {
		return true
	}
	if spec.Sandbox != nil {
		return true
	}
	if len(spec.Ports) > 0 || len(spec.Credentials) > 0 || len(spec.Arguments) > 0 {
		return true
	}
	if spec.Setup != nil && (len(spec.Setup.Install) > 0 || len(spec.Setup.Startup) > 0 || len(spec.Setup.Files) > 0) {
		return true
	}
	if spec.Permissions != nil && spec.Permissions.Network != nil &&
		(len(spec.Permissions.Network.Allow) > 0 || len(spec.Permissions.Network.Deny) > 0) {
		return true
	}
	for _, val := range spec.Env() {
		if val == "" {
			return true
		}
	}
	return false
}
