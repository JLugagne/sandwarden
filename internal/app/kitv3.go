package app

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/JLugagne/sandwarden/internal/sbx"
	"github.com/goccy/go-yaml"
)

// v3Descriptor is the subset of a SPEC-v3 kit descriptor the catalog renders.
// Unknown fields are ignored: the sbx CLI remains the reference validator.
type v3Descriptor struct {
	SchemaVersion string         `json:"schemaVersion"`
	Kind          string         `json:"kind"`
	DisplayName   string         `json:"displayName"`
	Description   string         `json:"description"`
	SourceURL     string         `json:"sourceUrl"`
	Version       string         `json:"version"`
	Capabilities  []v3Capability `json:"capabilities"`
}

type v3Capability struct {
	Type   string             `json:"type"`
	Group  *v3CapabilityGroup `json:"group"`
	Config map[string]any     `json:"config"`
}

type v3CapabilityGroup struct {
	Capabilities []v3Capability `json:"capabilities"`
}

type v3NetworkEntry struct {
	Hosts []string
}

func (e *v3NetworkEntry) UnmarshalJSON(data []byte) error {
	var host string
	if err := json.Unmarshal(data, &host); err == nil {
		e.Hosts = []string{host}
		return nil
	}
	var object struct {
		Hosts []string `json:"hosts"`
	}
	if err := json.Unmarshal(data, &object); err != nil {
		return err
	}
	e.Hosts = object.Hosts
	return nil
}

type v3NetworkRules struct {
	Allow []v3NetworkEntry `json:"allow"`
	Deny  []v3NetworkEntry `json:"deny"`
}

type v3NetworkConfig struct {
	Install *v3NetworkRules `json:"install"`
	Runtime *v3NetworkRules `json:"runtime"`
}

type v3LifecycleConfig struct {
	Install []sbx.KitCommand `json:"install"`
	Startup []sbx.KitCommand `json:"startup"`
	Files   []sbx.KitFile    `json:"files"`
}

type v3PortConfig struct {
	Name      string `json:"name"`
	Container int    `json:"container"`
	Transport string `json:"transport"`
}

var v3ArgRefPattern = regexp.MustCompile(`\$\{\{\s*kit\.args\.([A-Za-z_][A-Za-z0-9_]*)\s*\}\}`)

// parseV3KitSpec parses a SPEC-v3 descriptor locally. v3 descriptors carry no
// name, so name comes from the kit directory/reference.
func parseV3KitSpec(data []byte, name string) (sbx.KitSpec, error) {
	var rawMap map[string]any
	if err := yaml.Unmarshal(data, &rawMap); err != nil {
		return sbx.KitSpec{}, fmt.Errorf("parse kit descriptor: %w", err)
	}
	if rawMap == nil {
		return sbx.KitSpec{}, fmt.Errorf("parse kit descriptor: empty document")
	}
	jsonBytes, err := json.Marshal(rawMap)
	if err != nil {
		return sbx.KitSpec{}, fmt.Errorf("marshal kit descriptor JSON: %w", err)
	}
	var raw v3Descriptor
	if err := json.Unmarshal(jsonBytes, &raw); err != nil {
		return sbx.KitSpec{}, fmt.Errorf("decode kit descriptor: %w", err)
	}
	if raw.SchemaVersion != "3" {
		return sbx.KitSpec{}, fmt.Errorf("unsupported schemaVersion %q (want \"3\")", raw.SchemaVersion)
	}

	var arguments map[string]sbx.KitArgument
	if rawArgs, ok := rawMap["args"]; ok && rawArgs != nil {
		argsBytes, err := json.Marshal(rawArgs)
		if err != nil {
			return sbx.KitSpec{}, fmt.Errorf("marshal kit args: %w", err)
		}
		if err := json.Unmarshal(argsBytes, &arguments); err != nil {
			return sbx.KitSpec{}, fmt.Errorf("decode kit args: %w", err)
		}
	}
	argValues := v3ArgValues(arguments)
	expand := func(value string) string {
		return v3ArgRefPattern.ReplaceAllStringFunc(value, func(match string) string {
			sub := v3ArgRefPattern.FindStringSubmatch(match)
			if sub == nil {
				return match
			}
			if replacement, ok := argValues[sub[1]]; ok {
				return replacement
			}
			return match
		})
	}

	spec := sbx.KitSpec{
		SchemaVersion: raw.SchemaVersion,
		Kind:          strings.TrimSpace(raw.Kind),
		Name:          name,
		Version:       expand(raw.Version),
		DisplayName:   expand(raw.DisplayName),
		Description:   expand(raw.Description),
		SourceURL:     strings.TrimSpace(raw.SourceURL),
		Arguments:     arguments,
	}

	var network sbx.KitNetworkPolicy
	var setup sbx.KitSetup
	var ports []sbx.KitPort
	for _, capability := range flattenV3Capabilities(raw.Capabilities) {
		switch {
		case strings.HasPrefix(capability.Type, "com.docker.sandbox/network-policy@"):
			var config v3NetworkConfig
			if !decodeV3Config(capability.Config, &config) {
				continue
			}
			for _, rules := range []*v3NetworkRules{config.Install, config.Runtime} {
				if rules == nil {
					continue
				}
				network.Allow = appendV3Hosts(network.Allow, rules.Allow)
				network.Deny = appendV3Hosts(network.Deny, rules.Deny)
			}
		case capability.Type == "com.docker.sandbox/lifecycle@1":
			var config v3LifecycleConfig
			if !decodeV3Config(capability.Config, &config) {
				continue
			}
			setup.Install = append(setup.Install, config.Install...)
			setup.Startup = append(setup.Startup, config.Startup...)
			setup.Files = append(setup.Files, config.Files...)
		case capability.Type == "com.docker.sandbox/port@1":
			var config v3PortConfig
			if !decodeV3Config(capability.Config, &config) || config.Container == 0 {
				continue
			}
			ports = append(ports, sbx.KitPort{
				Container: config.Container,
				Protocol:  config.Transport,
				Name:      config.Name,
			})
		}
	}
	if len(network.Allow) > 0 || len(network.Deny) > 0 {
		spec.Permissions.Network = network
	}
	if len(setup.Install) > 0 || len(setup.Startup) > 0 || len(setup.Files) > 0 {
		spec.Setup = setup
	}
	if len(ports) > 0 {
		spec.Ports = ports
	}
	return spec, nil
}

func flattenV3Capabilities(items []v3Capability) []v3Capability {
	var out []v3Capability
	for _, item := range items {
		if item.Group != nil {
			out = append(out, flattenV3Capabilities(item.Group.Capabilities)...)
			continue
		}
		out = append(out, item)
	}
	return out
}

func decodeV3Config(config map[string]any, out any) bool {
	if config == nil {
		return false
	}
	raw, err := json.Marshal(config)
	if err != nil {
		return false
	}
	return json.Unmarshal(raw, out) == nil
}

func appendV3Hosts(dst []string, entries []v3NetworkEntry) []string {
	for _, entry := range entries {
		for _, host := range entry.Hosts {
			host = strings.TrimSpace(host)
			if host == "" {
				continue
			}
			duplicate := false
			for _, existing := range dst {
				if existing == host {
					duplicate = true
					break
				}
			}
			if !duplicate {
				dst = append(dst, host)
			}
		}
	}
	return dst
}

func v3ArgValues(arguments map[string]sbx.KitArgument) map[string]string {
	values := make(map[string]string, len(arguments))
	for name, argument := range arguments {
		switch {
		case argument.Default != nil:
			values[name] = *argument.Default
		case !argument.Required:
			values[name] = ""
		}
	}
	return values
}
