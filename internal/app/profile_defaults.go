package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/JLugagne/sandwarden/internal/fleet"
	"github.com/JLugagne/sandwarden/internal/sbx"
)

// ProfileMountTarget is one merged mount target of a sandbox, with the
// profiles that declare it.
type ProfileMountTarget struct {
	HostPath     string   `json:"host_path"`
	TargetPath   string   `json:"target_path"`
	ReadOnly     bool     `json:"read_only"`
	ProfileNames []string `json:"profile_names"`
}

// SandboxProfileMount is a profile mount as seen from one sandbox: the merged
// target plus its opt-out and live attachment state.
type SandboxProfileMount struct {
	ProfileMountTarget
	OptedOut bool `json:"opted_out"`
	Attached bool `json:"attached"`
}

// AddProfileMount declares a mount on a profile and converges its sandboxes.
func (a *App) AddProfileMount(ctx context.Context, profileSlug, hostPath, targetPath string, readOnly bool) (fleet.MountRef, error) {
	hostPath = fleet.ExpandHome(hostPath)
	if hostPath == "" {
		return fleet.MountRef{}, errors.New("host path is required")
	}
	if !filepath.IsAbs(hostPath) {
		return fleet.MountRef{}, errors.New("host path must be absolute")
	}
	targetPath = strings.TrimSpace(targetPath)
	if targetPath != "" && !filepath.IsAbs(targetPath) {
		return fleet.MountRef{}, errors.New("target path must be absolute")
	}
	lock, err := a.lockFleet()
	if err != nil {
		return fleet.MountRef{}, err
	}
	defer func() { _ = lock.Release() }()
	p, ok := a.Fleet.Profile(profileSlug)
	if !ok {
		return fleet.MountRef{}, fmt.Errorf("profile %q not found", profileSlug)
	}
	mount := fleet.MountRef{HostPath: hostPath, TargetPath: targetPath, ReadOnly: readOnly}
	replaced := false
	for i, m := range p.App.Mounts {
		if m.Key() == mount.Key() {
			p.App.Mounts[i] = mount
			replaced = true
			break
		}
	}
	if !replaced {
		p.App.Mounts = append(p.App.Mounts, mount)
	}
	if err := a.Fleet.SaveProfile(p); err != nil {
		return fleet.MountRef{}, err
	}
	a.reapplyProfileToSandboxes(ctx, p.Slug)
	a.Notify(TopicProfiles)
	a.Notify(TopicSandboxes)
	return mount, nil
}

// RemoveProfileMount drops a mount from a profile, detaches it from the
// sandboxes that had it attached, and forgets its opt-outs.
func (a *App) RemoveProfileMount(ctx context.Context, profileSlug, hostPath, targetPath string) error {
	hostPath = fleet.ExpandHome(hostPath)
	targetPath = strings.TrimSpace(targetPath)
	return a.withFleetLock(func() error {
		p, ok := a.Fleet.Profile(profileSlug)
		if !ok {
			return fmt.Errorf("profile %q not found", profileSlug)
		}
		removed := fleet.MountRef{HostPath: hostPath, TargetPath: targetPath}
		removedKey := removed.Key()
		normKey := fleet.MountRef{HostPath: hostPath, TargetPath: mountTarget(hostPath, targetPath)}.Key()
		kept := p.App.Mounts[:0]
		for _, m := range p.App.Mounts {
			if m.Key() == removedKey || (m.HostPath == hostPath && mountTarget(m.HostPath, m.TargetPath) == mountTarget(hostPath, targetPath)) {
				continue
			}
			kept = append(kept, m)
		}
		p.App.Mounts = kept
		if err := a.Fleet.SaveProfile(p); err != nil {
			return err
		}
		changedSandboxes := false
		for _, s := range a.sandboxesReferencingProfile(profileSlug) {
			optOutChanged := false
			if s.App.OptOuts != nil {
				keptOpt := make([]string, 0, len(s.App.OptOuts.Mounts))
				for _, k := range s.App.OptOuts.Mounts {
					if k == removedKey || k == normKey {
						optOutChanged = true
						continue
					}
					keptOpt = append(keptOpt, k)
				}
				if optOutChanged {
					s.App.OptOuts.Mounts = keptOpt
					if len(s.App.OptOuts.Mounts) == 0 && len(s.App.OptOuts.Caches) == 0 {
						s.App.OptOuts = nil
					}
					if err := a.Fleet.SaveSandbox(s); err != nil {
						return err
					}
				}
			}
			stale := []fleet.MountRef{removed}
			applied, errs := a.syncProfileMounts(ctx, s.Name(), stale)
			if optOutChanged || applied > 0 || len(errs) > 0 {
				a.Notify(TopicSandbox(s.Name()))
				changedSandboxes = true
			}
		}
		a.Notify(TopicProfiles)
		if changedSandboxes {
			a.Notify(TopicSandboxes)
		}
		return nil
	})
}

// AddProfileCache adds a shared cache to a profile and converges its
// sandboxes.
func (a *App) AddProfileCache(ctx context.Context, profileSlug, cacheSlug string) error {
	return a.withFleetLock(func() error {
		p, ok := a.Fleet.Profile(profileSlug)
		if !ok {
			return fmt.Errorf("profile %q not found", profileSlug)
		}
		if _, ok := a.Fleet.Cache(cacheSlug); !ok {
			return fmt.Errorf("cache %q not found", cacheSlug)
		}
		if slices.Contains(p.App.Caches, cacheSlug) {
			return nil
		}
		p.App.Caches = append(p.App.Caches, cacheSlug)
		if err := a.Fleet.SaveProfile(p); err != nil {
			return err
		}
		a.reapplyProfileToSandboxes(ctx, p.Slug)
		a.Notify(TopicProfiles)
		return nil
	})
}

// RemoveProfileCache drops a cache from a profile and detaches it from the
// sandboxes that had it attached.
func (a *App) RemoveProfileCache(ctx context.Context, profileSlug, cacheSlug string) error {
	return a.withFleetLock(func() error {
		p, ok := a.Fleet.Profile(profileSlug)
		if !ok {
			return fmt.Errorf("profile %q not found", profileSlug)
		}
		c, hasCache := a.Fleet.Cache(cacheSlug)
		kept := p.App.Caches[:0]
		for _, slug := range p.App.Caches {
			if slug == cacheSlug {
				continue
			}
			kept = append(kept, slug)
		}
		p.App.Caches = kept
		if err := a.Fleet.SaveProfile(p); err != nil {
			return err
		}
		for _, s := range a.sandboxesReferencingProfile(profileSlug) {
			a.ReapplyCaches(ctx, s.Name())
			if hasCache {
				_, _ = a.unmountStaleCaches(ctx, s.Name(), []fleet.Cache{*c})
			}
		}
		a.Notify(TopicProfiles)
		return nil
	})
}

// DetachProfileMount opts a sandbox out of one profile mount and unmounts it
// if no longer desired by direct mounts or another profile.
func (a *App) DetachProfileMount(ctx context.Context, name, hostPath, targetPath string) error {
	hostPath = fleet.ExpandHome(hostPath)
	targetPath = strings.TrimSpace(targetPath)
	return a.withFleetLock(func() error {
		if err := a.updateSandboxOptOut(ctx, name, func(o *fleet.SandboxOptOut) {
			key := fleet.MountRef{HostPath: hostPath, TargetPath: mountTarget(hostPath, targetPath)}.Key()
			if !slices.Contains(o.Mounts, key) {
				o.Mounts = append(o.Mounts, key)
			}
		}); err != nil {
			return err
		}
		a.Notify(TopicSandbox(name))
		stillDesired := false
		if s, ok := a.Fleet.SandboxByName(name); ok && sandboxDirectlyDesiresMount(s, hostPath, targetPath) {
			stillDesired = true
		}
		if !stillDesired {
			if targets, err := a.profileMountsForSandbox(ctx, name, nil); err == nil && targetStillDesired(targets, hostPath, targetPath) {
				stillDesired = true
			}
		}
		if !stillDesired {
			if info, err := a.Sbx.InspectSandbox(ctx, name); err == nil && info.Running() {
				if err := a.Sbx.UnmountFolderAt(ctx, name, hostPath, mountTarget(hostPath, targetPath)); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// ApplyProfileMount clears a sandbox opt-out and attaches the mount at once.
func (a *App) ApplyProfileMount(ctx context.Context, name, hostPath, targetPath string) error {
	hostPath = fleet.ExpandHome(hostPath)
	targetPath = strings.TrimSpace(targetPath)
	return a.withFleetLock(func() error {
		if err := a.updateSandboxOptOut(ctx, name, func(o *fleet.SandboxOptOut) {
			key := fleet.MountRef{HostPath: hostPath, TargetPath: mountTarget(hostPath, targetPath)}.Key()
			rawKey := fleet.MountRef{HostPath: hostPath, TargetPath: targetPath}.Key()
			kept := o.Mounts[:0]
			for _, k := range o.Mounts {
				if k != key && k != rawKey {
					kept = append(kept, k)
				}
			}
			o.Mounts = kept
		}); err != nil {
			return err
		}
		a.Notify(TopicSandbox(name))
		if _, errs := a.syncProfileMounts(ctx, name, nil); len(errs) > 0 {
			return errors.New(strings.Join(errs, "; "))
		}
		return nil
	})
}

// DetachProfileCache opts a sandbox out of one profile cache and unmounts it
// if no longer desired by direct attachments or another profile.
func (a *App) DetachProfileCache(ctx context.Context, name, cacheSlug string) error {
	return a.withFleetLock(func() error {
		if err := a.updateSandboxOptOut(ctx, name, func(o *fleet.SandboxOptOut) {
			if !slices.Contains(o.Caches, cacheSlug) {
				o.Caches = append(o.Caches, cacheSlug)
			}
		}); err != nil {
			return err
		}
		a.Notify(TopicSandbox(name))
		if c, ok := a.Fleet.Cache(cacheSlug); ok {
			desired, err := a.desiredCaches(ctx, name)
			if err == nil && !cacheInList(desired, cacheSlug) {
				if info, err := a.Sbx.InspectSandbox(ctx, name); err == nil && info.Running() {
					if mounts, err := a.Sbx.Mounts(ctx, name); err == nil && cacheMounted(mounts, *c) {
						if err := a.Sbx.UnmountFolderAt(ctx, name, c.App.HostPath, c.App.EffectiveTarget()); err != nil {
							return err
						}
					}
				}
			}
		}
		return nil
	})
}

// ApplyProfileCache clears a sandbox opt-out and attaches the cache at once.
func (a *App) ApplyProfileCache(ctx context.Context, name, cacheSlug string) error {
	return a.withFleetLock(func() error {
		if err := a.updateSandboxOptOut(ctx, name, func(o *fleet.SandboxOptOut) {
			kept := o.Caches[:0]
			for _, slug := range o.Caches {
				if slug != cacheSlug {
					kept = append(kept, slug)
				}
			}
			o.Caches = kept
		}); err != nil {
			return err
		}
		a.Notify(TopicSandbox(name))
		if c, ok := a.Fleet.Cache(cacheSlug); ok && c.App.IsEnabled() {
			if info, err := a.Sbx.InspectSandbox(ctx, name); err == nil && info.Running() {
				live, err := a.Sbx.Mounts(ctx, name)
				if err != nil {
					return err
				}
				current, err := a.releaseDriftedMount(ctx, name, live, c.App.HostPath, c.App.EffectiveTarget(), c.App.ReadOnly)
				if err != nil {
					return err
				}
				if !current {
					if err := a.mountCache(ctx, name, *c); err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
}

// profileMountsForSandbox merges the mounts every referenced profile
// declares, applying the sandbox's opt-outs.
func (a *App) profileMountsForSandbox(ctx context.Context, name string, live []sbx.MountInfo) ([]SandboxProfileMount, error) {
	s, ok := a.Fleet.SandboxByName(name)
	if !ok {
		return nil, nil
	}
	optedOut := map[string]bool{}
	if s.App.OptOuts != nil {
		for _, key := range s.App.OptOuts.Mounts {
			optedOut[key] = true
		}
	}
	type key struct{ host, target string }
	grouped := map[key]*SandboxProfileMount{}
	var order []key
	for _, p := range a.profilesForSandbox(s) {
		for _, m := range p.App.Mounts {
			normTarget := mountTarget(m.HostPath, m.TargetPath)
			k := key{m.HostPath, normTarget}
			target, ok := grouped[k]
			if !ok {
				target = &SandboxProfileMount{ProfileMountTarget: ProfileMountTarget{
					HostPath:   m.HostPath,
					TargetPath: m.TargetPath,
					ReadOnly:   m.ReadOnly,
				}}
				grouped[k] = target
				order = append(order, k)
			}
			target.ReadOnly = target.ReadOnly || m.ReadOnly
			if label := p.Label(); !slices.Contains(target.ProfileNames, label) {
				target.ProfileNames = append(target.ProfileNames, label)
			}
		}
	}
	out := make([]SandboxProfileMount, 0, len(order))
	for _, k := range order {
		target := grouped[k]
		target.OptedOut = optedOut[fleet.MountRef{HostPath: target.HostPath, TargetPath: target.TargetPath}.Key()] ||
			optedOut[fleet.MountRef{HostPath: target.HostPath, TargetPath: k.target}.Key()]
		target.Attached = mountPresent(live, target.HostPath, target.TargetPath)
		sort.Strings(target.ProfileNames)
		out = append(out, *target)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].HostPath != out[j].HostPath {
			return out[i].HostPath < out[j].HostPath
		}
		return out[i].TargetPath < out[j].TargetPath
	})
	return out, nil
}

// syncProfileMounts attaches every desired profile mount that is missing and
// detaches the stale candidates the caller knows are gone. It reads the fleet
// and the daemon only; callers hold the fleet lock when it is part of a
// mutation.
func (a *App) syncProfileMounts(ctx context.Context, name string, stale []fleet.MountRef) (int, []string) {
	info, err := a.Sbx.InspectSandbox(ctx, name)
	if err != nil || !info.Running() {
		return 0, nil
	}
	targets, err := a.profileMountsForSandbox(ctx, name, nil)
	if err != nil {
		return 0, []string{err.Error()}
	}
	live, err := a.Sbx.Mounts(ctx, name)
	if err != nil {
		return 0, []string{err.Error()}
	}
	applied := 0
	var errs []string
	for i := range targets {
		targets[i].Attached = mountPresent(live, targets[i].HostPath, targets[i].TargetPath)
		if targets[i].OptedOut {
			continue
		}
		current, err := a.releaseDriftedMount(ctx, name, live, targets[i].HostPath, targets[i].TargetPath, targets[i].ReadOnly)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", targets[i].HostPath, err))
			continue
		}
		if current {
			continue
		}
		if err := a.mountRef(ctx, name, fleet.MountRef{HostPath: targets[i].HostPath, TargetPath: targets[i].TargetPath, ReadOnly: targets[i].ReadOnly}); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", targets[i].HostPath, err))
			continue
		}
		applied++
	}
	unmounted := 0
	for _, m := range stale {
		if targetStillDesired(targets, m.HostPath, m.TargetPath) || !mountPresent(live, m.HostPath, m.TargetPath) {
			continue
		}
		if err := a.Sbx.UnmountFolderAt(ctx, name, m.HostPath, mountTarget(m.HostPath, m.TargetPath)); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", m.HostPath, err))
			continue
		}
		unmounted++
	}
	if applied > 0 || unmounted > 0 {
		a.Notify(TopicSandbox(name))
	}
	return applied, errs
}

// syncDirectMounts attaches the sandbox's own declared mounts. The caller
// holds the fleet lock.
func (a *App) syncDirectMounts(ctx context.Context, name string) (int, []string) {
	s, ok := a.Fleet.SandboxByName(name)
	if !ok {
		return 0, nil
	}
	info, err := a.Sbx.InspectSandbox(ctx, name)
	if err != nil || !info.Running() {
		return 0, nil
	}
	live, err := a.Sbx.Mounts(ctx, name)
	if err != nil {
		return 0, []string{err.Error()}
	}
	applied := 0
	var errs []string
	for _, m := range s.App.Mounts {
		current, err := a.releaseDriftedMount(ctx, name, live, m.HostPath, m.TargetPath, m.ReadOnly)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", m.HostPath, err))
			continue
		}
		if current {
			continue
		}
		if err := a.mountRef(ctx, name, m); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", m.HostPath, err))
			continue
		}
		applied++
	}
	if applied > 0 {
		a.Notify(TopicSandbox(name))
	}
	return applied, errs
}

// mountRef binds a host path into a running sandbox, creating the target.
func (a *App) mountRef(ctx context.Context, name string, m fleet.MountRef) error {
	if target := m.EffectiveTarget(); target != "" {
		if info, err := os.Stat(m.HostPath); err == nil && !info.IsDir() {
			target = path.Dir(target)
		}
		_ = a.Sbx.MkdirAll(ctx, name, target)
	}
	return a.Sbx.MountFolderAt(ctx, name, m.HostPath, m.EffectiveTarget(), m.ReadOnly)
}

// reapplyProfileToSandboxes converges every sandbox referencing a profile.
// The caller holds the fleet lock.
func (a *App) reapplyProfileToSandboxes(ctx context.Context, profileSlug string) {
	for _, s := range a.sandboxesReferencingProfile(profileSlug) {
		if _, errs := a.syncProfileMounts(ctx, s.Name(), nil); len(errs) > 0 {
			a.Notify(TopicSandbox(s.Name()))
		}
		a.ReapplyCaches(ctx, s.Name())
	}
}

func (a *App) sandboxesReferencingProfile(profileSlug string) []*fleet.Sandbox {
	if p, ok := a.Fleet.Profile(profileSlug); ok && p.App.Global {
		all := a.Fleet.Sandboxes()
		out := make([]*fleet.Sandbox, 0, len(all))
		return append(out, all...)
	}
	out := []*fleet.Sandbox{}
	for _, s := range a.Fleet.Sandboxes() {
		if slices.Contains(s.App.Profiles, profileSlug) {
			out = append(out, s)
		}
	}
	return out
}

func sandboxDirectlyDesiresMount(s *fleet.Sandbox, hostPath, targetPath string) bool {
	want := mountTarget(hostPath, targetPath)
	for _, m := range s.App.Mounts {
		if m.HostPath == hostPath && mountTarget(m.HostPath, m.TargetPath) == want {
			return true
		}
	}
	return false
}

// updateSandboxOptOut mutates a sandbox's opt-out block and saves the file.
// The caller holds the fleet lock.
func (a *App) updateSandboxOptOut(ctx context.Context, name string, mutate func(*fleet.SandboxOptOut)) error {
	s, err := a.ensureSandboxConfig(ctx, name)
	if err != nil {
		return err
	}
	if s.App.OptOuts == nil {
		s.App.OptOuts = &fleet.SandboxOptOut{}
	}
	mutate(s.App.OptOuts)
	if len(s.App.OptOuts.Mounts) == 0 && len(s.App.OptOuts.Caches) == 0 {
		s.App.OptOuts = nil
	}
	return a.Fleet.SaveSandbox(s)
}

// mountPresent reports whether a host path is attached at its target.
func mountPresent(mounts []sbx.MountInfo, hostPath, targetPath string) bool {
	want := mountTarget(hostPath, targetPath)
	for _, m := range mounts {
		if m.HostPath != hostPath {
			continue
		}
		if mountTarget(m.HostPath, m.Target) == want {
			return true
		}
	}
	return false
}

// releaseDriftedMount reports whether the live bind of hostPath already
// matches the declared mode. A bind present with the other read-only mode is
// unmounted so the caller re-binds it.
func (a *App) releaseDriftedMount(ctx context.Context, name string, live []sbx.MountInfo, hostPath, targetPath string, readOnly bool) (bool, error) {
	want := mountTarget(hostPath, targetPath)
	for _, m := range live {
		if m.HostPath != hostPath || mountTarget(m.HostPath, m.Target) != want {
			continue
		}
		if m.ReadOnly == readOnly {
			return true, nil
		}
		return false, a.Sbx.UnmountFolderAt(ctx, name, hostPath, targetPath)
	}
	return false, nil
}

// targetStillDesired reports whether merged targets still want a mount.
func targetStillDesired(targets []SandboxProfileMount, hostPath, targetPath string) bool {
	for _, t := range targets {
		if t.OptedOut {
			continue
		}
		if t.HostPath == hostPath && mountTarget(t.HostPath, t.TargetPath) == mountTarget(hostPath, targetPath) {
			return true
		}
	}
	return false
}

// mountTarget normalizes an empty target to the host path.
func mountTarget(hostPath, targetPath string) string {
	if strings.TrimSpace(targetPath) == "" {
		return hostPath
	}
	return targetPath
}

func mountRefFor(hostPath, targetPath string, readOnly bool) fleet.MountRef {
	return fleet.MountRef{HostPath: hostPath, TargetPath: targetPath, ReadOnly: readOnly}
}
