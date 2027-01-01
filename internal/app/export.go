package app

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/JLugagne/sandwarden/internal/fleet"
	"github.com/JLugagne/sandwarden/internal/sbx"
	"github.com/goccy/go-yaml"
)

// SbxenvExport is one sandbox rendered as an sbxenv.yaml document plus the
// sandbox fields the format cannot express.
type SbxenvExport struct {
	Slug        string
	Name        string
	Document    []byte
	Unsupported []string
	// additionalTargets are the custom mount targets the document carries in
	// additionalWorkspaces. They are reported when the installed sbx predates
	// v0.51.0.
	additionalTargets []string
}

type sbxenvPort = fleet.SbxenvPort

var (
	sbxenvParsePort = fleet.ParseSbxenvPort
	sbxenvKitName   = fleet.SbxenvKitName
)

// ExportSbxenv renders a sandbox's spec and sidecar as an sbxenv.yaml
// document. The sandbox is resolved by canonical name first, then by slug.
// The document is built from the files alone: neither the daemon nor
// `sbx env` is needed. Every field sbxenv cannot express is listed in
// Unsupported instead of being dropped silently.
func (a *App) ExportSbxenv(name string) (SbxenvExport, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return SbxenvExport{}, errors.New("sandbox name is required")
	}
	s, ok := a.Fleet.SandboxByName(name)
	if !ok {
		s, ok = a.Fleet.Sandbox(name)
	}
	if !ok {
		return SbxenvExport{}, fmt.Errorf("sandbox %q not found in the config directory", name)
	}
	result, err := renderSbxenv(s)
	if err != nil {
		return SbxenvExport{}, err
	}
	// The compatibility annotation needs a live client; export stays usable
	// from tests that build an App around the fleet alone.
	if a.Sbx != nil {
		v, _ := a.Sbx.Version(context.Background())
		annotateSbxenvCompatibility(&result, v)
	}
	return result, nil
}

// annotateSbxenvCompatibility reports the additional-workspace mount targets
// the installed sbx cannot honor. The targets stay in the document: the export
// is informational, not a silent downgrade.
func annotateSbxenvCompatibility(result *SbxenvExport, v sbx.Version) {
	if result == nil || len(result.additionalTargets) == 0 || v.AtLeast("v0.51.0") {
		return
	}
	result.Unsupported = append(result.Unsupported, fmt.Sprintf(
		"additionalWorkspaces[].target %s requires sbx v0.51.0 or later; installed sbx is %s (the target is kept in the document)",
		strings.Join(result.additionalTargets, ", "), v,
	))
}

// renderSbxenv maps one sandbox onto the sbxenv schema via fleet.BuildSbxenv.
func renderSbxenv(s *fleet.Sandbox) (SbxenvExport, error) {
	if strings.TrimSpace(s.Spec.Agent()) == "" {
		return SbxenvExport{}, fmt.Errorf("sandbox %q has no requires.agent; sbxenv.yaml requires an agent", s.Label())
	}
	doc, report := fleet.BuildSbxenv(s.Name(), s.Spec, s.App)
	if c := s.App.Create; c != nil {
		sbxenvCreateReport(c, &report)
	}
	sbxenvSpecReport(s, doc.Name, &report)
	sbxenvSidecarReport(s, &report)
	document, err := yaml.Marshal(doc)
	if err != nil {
		return SbxenvExport{}, fmt.Errorf("encode sbxenv.yaml for %q: %w", s.Label(), err)
	}
	var targets []string
	for _, workspace := range doc.AdditionalWorkspaces {
		if target := strings.TrimSpace(workspace.Target); target != "" {
			targets = append(targets, target)
		}
	}
	return SbxenvExport{Slug: s.Slug, Name: s.Name(), Document: document, Unsupported: report, additionalTargets: targets}, nil
}

// sbxenvCreateReport lists the recorded create parameters sbxenv cannot hold.
func sbxenvCreateReport(c *fleet.SandboxCreate, report *[]string) {
	if c.CPUs > 0 {
		sbxenvUnsupported(report, "create.cpus", strconv.Itoa(c.CPUs))
	}
	if c.Memory != "" {
		sbxenvUnsupported(report, "create.memory", c.Memory)
	}
	if c.Template != "" {
		sbxenvUnsupported(report, "create.template", c.Template)
	}
	if c.DaemonProfile != "" {
		sbxenvUnsupported(report, "create.daemonProfile", c.DaemonProfile)
	}
	if c.Skills != "" {
		sbxenvUnsupported(report, "create.skills", c.Skills)
	}
	if len(c.StaticMCP) > 0 {
		sbxenvUnsupported(report, "create.staticMcp", strings.Join(cleanStrings(c.StaticMCP), ", "))
	}
	if len(c.EnvFiles) > 0 {
		sbxenvUnsupported(report, "create.envFiles", strings.Join(cleanStrings(c.EnvFiles), ", "))
	}
	if len(c.KitArgsFiles) > 0 {
		sbxenvUnsupported(report, "create.kitArgsFiles", strings.Join(cleanStrings(c.KitArgsFiles), ", "))
	}
	if c.NetworkPolicy != "" {
		sbxenvUnsupported(report, "create.networkPolicy", c.NetworkPolicy)
	}
	if c.Incomplete {
		*report = append(*report, "create is marked incomplete; the export may be missing create parameters")
	}
}

// sbxenvSpecReport lists the spec fields sbxenv cannot hold.
func sbxenvSpecReport(s *fleet.Sandbox, exportedName string, report *[]string) {
	spec := s.Spec
	if d := strings.TrimSpace(spec.DisplayName); d != "" && d != exportedName && d != strings.TrimSpace(s.Name()) {
		sbxenvUnsupported(report, "displayName", d)
	}
	if spec.Description != "" {
		sbxenvUnsupported(report, "description", spec.Description)
	}
	if spec.SourceURL != "" {
		sbxenvUnsupported(report, "sourceURL", spec.SourceURL)
	}
	if box := spec.Sandbox; box != nil {
		if box.Image != "" {
			sbxenvUnsupported(report, "spec.sandbox.image", box.Image)
		}
		if len(box.Entrypoint) > 0 {
			sbxenvUnsupported(report, "spec.sandbox.entrypoint", strings.Join(box.Entrypoint, " "))
		}
		if box.Command != nil && (box.Command.Default != "" || box.Command.Interactive != "") {
			sbxenvUnsupported(report, "spec.sandbox.command", "")
		}
		if box.Resources != nil {
			if box.Resources.CPU != 0 {
				sbxenvUnsupported(report, "spec.sandbox.resources.cpu", strconv.FormatFloat(box.Resources.CPU, 'g', -1, 64))
			}
			if box.Resources.Memory != "" {
				sbxenvUnsupported(report, "spec.sandbox.resources.memory", box.Resources.Memory)
			}
		}
	}
	if len(spec.Ports) > 0 {
		values := make([]string, 0, len(spec.Ports))
		for _, port := range spec.Ports {
			value := strconv.Itoa(port.Container)
			if port.Protocol != "" {
				value += "/" + port.Protocol
			}
			values = append(values, value)
		}
		sbxenvUnsupported(report, "spec.ports", strings.Join(values, ", "))
	}
	if allow := cleanStrings(spec.NetworkAllow()); len(allow) > 0 {
		sbxenvUnsupported(report, "permissions.network.allow", strings.Join(allow, ", "))
	}
	if deny := cleanStrings(spec.NetworkDeny()); len(deny) > 0 {
		sbxenvUnsupported(report, "permissions.network.deny", strings.Join(deny, ", "))
	}
	if setup := spec.Setup; setup != nil {
		if n := len(setup.Install); n > 0 {
			sbxenvUnsupported(report, "spec.setup.install", sbxenvEntryCount(n))
		}
		if n := len(setup.Startup); n > 0 {
			sbxenvUnsupported(report, "spec.setup.startup", sbxenvEntryCount(n))
		}
		if n := len(setup.Files); n > 0 {
			sbxenvUnsupported(report, "spec.setup.files", sbxenvEntryCount(n))
		}
	}
	if n := len(spec.Credentials); n > 0 {
		sbxenvUnsupported(report, "spec.credentials", sbxenvEntryCount(n))
	}
	if len(spec.Arguments) > 0 {
		keys := make([]string, 0, len(spec.Arguments))
		for key := range spec.Arguments {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		sbxenvUnsupported(report, "spec.arguments", strings.Join(keys, ", "))
	}
}

// sbxenvSidecarReport lists the sidecar fields sbxenv cannot hold.
func sbxenvSidecarReport(s *fleet.Sandbox, report *[]string) {
	if values := cleanStrings(s.App.Profiles); len(values) > 0 {
		sbxenvUnsupported(report, "profiles", strings.Join(values, ", "))
	}
	if values := cleanStrings(s.App.Caches); len(values) > 0 {
		sbxenvUnsupported(report, "caches", strings.Join(values, ", "))
	}
	if len(s.App.Skills) > 0 {
		values := make([]string, 0, len(s.App.Skills))
		for _, skill := range s.App.Skills {
			values = append(values, skill.Store+":"+skill.Kind+":"+skill.Name)
		}
		sbxenvUnsupported(report, "skills", strings.Join(values, ", "))
	}
	if len(s.App.Mounts) > 0 {
		values := make([]string, 0, len(s.App.Mounts))
		for _, mount := range s.App.Mounts {
			values = append(values, mount.Key())
		}
		sbxenvUnsupported(report, "mounts", strings.Join(values, ", "))
	}
	if args := strings.TrimSpace(s.App.RunArgs); args != "" {
		sbxenvUnsupported(report, "runArgs", args)
	}
	if optOuts := s.App.OptOuts; optOuts != nil {
		if values := cleanStrings(optOuts.Mounts); len(values) > 0 {
			sbxenvUnsupported(report, "optOuts.mounts", strings.Join(values, ", "))
		}
		if values := cleanStrings(optOuts.Caches); len(values) > 0 {
			sbxenvUnsupported(report, "optOuts.caches", strings.Join(values, ", "))
		}
	}
}

// sbxenvUnsupported appends one report line.
func sbxenvUnsupported(report *[]string, field, detail string) {
	line := field + " cannot be expressed in sbxenv.yaml"
	if detail != "" {
		line += " (" + detail + ")"
	}
	*report = append(*report, line)
}

// sbxenvEntryCount describes a list length.
func sbxenvEntryCount(n int) string {
	if n == 1 {
		return "1 entry"
	}
	return strconv.Itoa(n) + " entries"
}
