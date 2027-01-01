package kits

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
)

// Candidate is a directory inside a kit repository that holds a kit
// descriptor (a v2 spec.yaml or a v3 <kit>.yaml / comment descriptor).
type Candidate struct {
	Name          string `json:"name"`
	RelPath       string `json:"rel_path"`
	Descriptor    string `json:"descriptor,omitempty"`
	SchemaVersion string `json:"schema_version,omitempty"`
}

// skippedDirs are repository subtrees that never hold kit artifacts but can be
// large or numerous.
var skippedDirs = map[string]bool{
	".git":         true,
	".github":      true,
	".agents":      true,
	".claude":      true,
	"node_modules": true,
	"vendor":       true,
	"testdata":     true,
}

// Discover returns every directory under root that holds a kit descriptor. A
// directory holding a descriptor is not descended into, so a kit's own files
// (including a legacy/ descriptor nested beside a kit) are never mistaken for
// nested kits. v3 descriptors follow the `<dir>/<dir>.yaml` naming convention
// so retired or shared directories are not listed as kits.
func Discover(root string) ([]Candidate, error) {
	info, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("kit repository %q is not a directory", root)
	}
	var out []Candidate
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !entry.IsDir() {
			return nil
		}
		if path != root && skippedDirs[entry.Name()] {
			return fs.SkipDir
		}
		desc, ok := FindDescriptor(path)
		if !ok {
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			rel = path
		}
		out = append(out, Candidate{
			Name:          filepath.Base(path),
			RelPath:       filepath.ToSlash(rel),
			Descriptor:    filepath.ToSlash(filepath.Join(rel, desc.File)),
			SchemaVersion: desc.SchemaVersion,
		})
		return fs.SkipDir
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RelPath < out[j].RelPath })
	return out, nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
