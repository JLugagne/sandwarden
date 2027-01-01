package fleet

import (
	"reflect"

	"github.com/goccy/go-yaml"
)

func cloneAny(v any) any {
	switch val := v.(type) {
	case nil:
		return nil
	case map[string]any:
		if val == nil {
			return map[string]any(nil)
		}
		cp := make(map[string]any, len(val))
		for k, item := range val {
			cp[k] = cloneAny(item)
		}
		return cp
	case map[any]any:
		if val == nil {
			return map[any]any(nil)
		}
		cp := make(map[any]any, len(val))
		for k, item := range val {
			cp[cloneAny(k)] = cloneAny(item)
		}
		return cp
	case []any:
		if val == nil {
			return []any(nil)
		}
		cp := make([]any, len(val))
		for i, item := range val {
			cp[i] = cloneAny(item)
		}
		return cp
	case []string:
		return append([]string(nil), val...)
	case yaml.MapSlice:
		return cloneMapSlice(val)
	case yaml.MapItem:
		return yaml.MapItem{Key: cloneAny(val.Key), Value: cloneAny(val.Value)}
	case SbxenvKitEntry:
		val.Args = cloneMapSlice(val.Args)
		return val
	case *SbxenvKitEntry:
		if val == nil {
			return (*SbxenvKitEntry)(nil)
		}
		cp := *val
		cp.Args = cloneMapSlice(val.Args)
		return &cp
	default:
		rv := reflect.ValueOf(v)
		if !rv.IsValid() {
			return v
		}
		return cloneReflectValue(rv).Interface()
	}
}

func cloneReflectValue(rv reflect.Value) reflect.Value {
	if !rv.IsValid() {
		return rv
	}
	switch rv.Kind() {
	case reflect.Interface:
		if rv.IsNil() {
			return rv
		}
		return reflect.ValueOf(cloneAny(rv.Interface()))
	case reflect.Ptr:
		if rv.IsNil() {
			return rv
		}
		cp := reflect.New(rv.Type().Elem())
		cp.Elem().Set(cloneReflectValue(rv.Elem()))
		return cp
	case reflect.Map:
		if rv.IsNil() {
			return rv
		}
		cp := reflect.MakeMapWithSize(rv.Type(), rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			cp.SetMapIndex(cloneReflectValue(iter.Key()), cloneReflectValue(iter.Value()))
		}
		return cp
	case reflect.Slice:
		if rv.IsNil() {
			return rv
		}
		cp := reflect.MakeSlice(rv.Type(), rv.Len(), rv.Len())
		for i := range rv.Len() {
			cp.Index(i).Set(cloneReflectValue(rv.Index(i)))
		}
		return cp
	case reflect.Array:
		cp := reflect.New(rv.Type()).Elem()
		for i := range rv.Len() {
			cp.Index(i).Set(cloneReflectValue(rv.Index(i)))
		}
		return cp
	default:
		return rv
	}
}

func cloneMapSlice(s yaml.MapSlice) yaml.MapSlice {
	if s == nil {
		return nil
	}
	cp := make(yaml.MapSlice, len(s))
	for i, item := range s {
		cp[i] = yaml.MapItem{
			Key:   cloneAny(item.Key),
			Value: cloneAny(item.Value),
		}
	}
	return cp
}

// Clone returns a deep copy of the spec.
func (s Spec) Clone() Spec {
	c := s
	if s.Requires != nil {
		r := *s.Requires
		c.Requires = &r
	}
	if s.Sandbox != nil {
		sb := *s.Sandbox
		sb.Entrypoint = append([]string(nil), s.Sandbox.Entrypoint...)
		if s.Sandbox.Command != nil {
			cmd := *s.Sandbox.Command
			sb.Command = &cmd
		}
		if s.Sandbox.Resources != nil {
			res := *s.Sandbox.Resources
			sb.Resources = &res
		}
		c.Sandbox = &sb
	}
	if s.Environment != nil {
		env := SpecEnv{Variables: make(map[string]string, len(s.Environment.Variables))}
		for k, v := range s.Environment.Variables {
			env.Variables[k] = v
		}
		c.Environment = &env
	}
	c.Ports = append([]SpecPort(nil), s.Ports...)
	if s.Permissions != nil {
		p := *s.Permissions
		if s.Permissions.Network != nil {
			n := *s.Permissions.Network
			n.Allow = append([]string(nil), s.Permissions.Network.Allow...)
			n.Deny = append([]string(nil), s.Permissions.Network.Deny...)
			p.Network = &n
		}
		c.Permissions = &p
	}
	if s.Setup != nil {
		setup := *s.Setup
		setup.Install = append([]SpecCommand(nil), s.Setup.Install...)
		setup.Startup = append([]SpecCommand(nil), s.Setup.Startup...)
		setup.Files = append([]SpecFile(nil), s.Setup.Files...)
		c.Setup = &setup
	}
	if s.Credentials != nil {
		creds := make([]any, len(s.Credentials))
		for i, item := range s.Credentials {
			creds[i] = cloneAny(item)
		}
		c.Credentials = creds
	}
	if s.Arguments != nil {
		args := make(map[string]any, len(s.Arguments))
		for k, v := range s.Arguments {
			args[k] = cloneAny(v)
		}
		c.Arguments = args
	}
	return c
}

// Clone returns a deep copy of the sidecar.
func (a SandboxApp) Clone() SandboxApp {
	c := a
	if a.Create != nil {
		create := *a.Create
		create.Workspaces = append([]string(nil), a.Create.Workspaces...)
		create.Publish = append([]string(nil), a.Create.Publish...)
		create.Kits = append([]string(nil), a.Create.Kits...)
		create.KitArgs = append([]string(nil), a.Create.KitArgs...)
		create.KitArgsFiles = append([]string(nil), a.Create.KitArgsFiles...)
		create.EnvFiles = append([]string(nil), a.Create.EnvFiles...)
		create.StaticMCP = append([]string(nil), a.Create.StaticMCP...)
		c.Create = &create
	}
	c.Profiles = append([]string(nil), a.Profiles...)
	c.Caches = append([]string(nil), a.Caches...)
	c.Skills = append([]SkillRef(nil), a.Skills...)
	c.Mounts = append([]MountRef(nil), a.Mounts...)
	if a.OptOuts != nil {
		out := *a.OptOuts
		out.Mounts = append([]string(nil), a.OptOuts.Mounts...)
		out.Caches = append([]string(nil), a.OptOuts.Caches...)
		c.OptOuts = &out
	}
	return c
}

// Clone returns a deep copy of the sidecar.
func (a ProfileApp) Clone() ProfileApp {
	c := a
	c.Mounts = append([]MountRef(nil), a.Mounts...)
	c.Caches = append([]string(nil), a.Caches...)
	c.Skills = append([]SkillRef(nil), a.Skills...)
	return c
}

// Clone returns a deep copy of the cache definition.
func (a CacheApp) Clone() CacheApp {
	c := a
	if a.AutoAttach != nil {
		v := *a.AutoAttach
		c.AutoAttach = &v
	}
	if a.Enabled != nil {
		v := *a.Enabled
		c.Enabled = &v
	}
	return c
}

// Clone returns a deep copy of the registration.
func (r *StoreReg) Clone() *StoreReg {
	if r == nil {
		return nil
	}
	c := *r
	return &c
}

// Clone returns a deep copy of the configuration.
func (c AppConfig) Clone() AppConfig {
	out := c
	if c.Terminals.Enabled != nil {
		enabled := append([]string(nil), (*c.Terminals.Enabled)...)
		out.Terminals.Enabled = &enabled
	}
	return out
}
