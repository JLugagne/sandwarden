package kits

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// SchemaVersionV3 is the schemaVersion of the descriptor format introduced by
// sbx v0.54+ (SPEC-v3).
const SchemaVersionV3 = "3"

const (
	schemaVersionV2 = "2"
	v3SyntaxLine    = "# syntax=docker/sandbox-kit:3"
)

// Descriptor identifies the manifest file that makes a directory a kit.
type Descriptor struct {
	// File is the descriptor filename relative to the kit directory.
	File string
	// SchemaVersion is "2" for a v2 spec.yaml and "3" for a v3 descriptor.
	SchemaVersion string
}

// FindDescriptor returns the kit descriptor directly inside dir, if any. A
// v2 spec.yaml wins over a v3 descriptor. A v3 descriptor must be named after
// its directory, matching kit root discovery: `<dir>/<dir>.yaml` whose first
// line is the sandbox-kit:3 syntax directive, or `<dir>.dockerfile` carrying
// the descriptor in a `# kit:` comment block. The stem rule keeps shared
// directories (spec/, tck/, scripts/) and retired nested trees such as
// `<kit>/legacy/` from being mistaken for kits.
func FindDescriptor(dir string) (Descriptor, bool) {
	if fileExists(filepath.Join(dir, "spec.yaml")) {
		return Descriptor{File: "spec.yaml", SchemaVersion: schemaVersionV2}, true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Descriptor{}, false
	}
	base := filepath.Base(filepath.Clean(dir))
	var candidates []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if descriptorStem(name) != base {
			continue
		}
		lower := strings.ToLower(name)
		path := filepath.Join(dir, name)
		switch {
		case strings.HasSuffix(lower, ".yaml"), strings.HasSuffix(lower, ".yml"):
			if fileHasV3Syntax(path) {
				candidates = append(candidates, name)
			}
		case strings.HasSuffix(lower, ".dockerfile"):
			if fileHasV3Syntax(path) && fileHasCommentDescriptor(path) {
				candidates = append(candidates, name)
			}
		}
	}
	if len(candidates) == 0 {
		return Descriptor{}, false
	}
	sort.Strings(candidates)
	return Descriptor{File: candidates[0], SchemaVersion: SchemaVersionV3}, true
}

// ReadDescriptor returns the descriptor YAML bytes at path, extracting the
// `# kit:` comment block when path is a comment-descriptor Dockerfile.
func ReadDescriptor(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	lower := strings.ToLower(path)
	if strings.HasSuffix(lower, ".yaml") || strings.HasSuffix(lower, ".yml") {
		return data, nil
	}
	return extractCommentDescriptor(data)
}

func descriptorStem(name string) string {
	lower := strings.ToLower(name)
	if lower == "dockerfile" {
		return name
	}
	return strings.TrimSuffix(name, filepath.Ext(name))
}

// fileHasV3Syntax reports whether path's first line is the v3 syntax
// directive, tolerating a UTF-8 BOM and CRLF line endings.
func fileHasV3Syntax(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	reader := bufio.NewReader(io.LimitReader(file, 512))
	line, err := reader.ReadString('\n')
	if err != nil && line == "" {
		return false
	}
	line = strings.TrimPrefix(line, "\ufeff")
	line = strings.TrimSpace(line)
	return line == v3SyntaxLine
}

func fileHasCommentDescriptor(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		if strings.TrimSpace(scanner.Text()) == "# kit:" {
			return true
		}
	}
	return false
}

// extractCommentDescriptor pulls the YAML document out of a Dockerfile
// `# kit:` comment block. The block ends at a non-comment line or at the
// second `# syntax=` stanza that starts the content recipe.
func extractCommentDescriptor(data []byte) ([]byte, error) {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.TrimPrefix(text, "\ufeff")
	lines := strings.Split(text, "\n")
	start := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == "# kit:" {
			start = i + 1
			break
		}
	}
	if start < 0 {
		return nil, fmt.Errorf("dockerfile has no # kit: comment descriptor")
	}
	var block []string
	for _, line := range lines[start:] {
		trimmedLeft := strings.TrimLeft(line, " \t")
		if !strings.HasPrefix(trimmedLeft, "#") {
			break
		}
		content := strings.TrimPrefix(trimmedLeft, "#")
		if strings.HasPrefix(strings.TrimSpace(content), "syntax=") {
			break
		}
		content = strings.TrimPrefix(content, " ")
		block = append(block, content)
	}
	if len(block) == 0 {
		return nil, fmt.Errorf("empty # kit: comment descriptor")
	}
	return []byte(dedent(strings.Join(block, "\n")) + "\n"), nil
}

func dedent(text string) string {
	lines := strings.Split(text, "\n")
	indent := -1
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		n := len(line) - len(strings.TrimLeft(line, " \t"))
		if indent < 0 || n < indent {
			indent = n
		}
	}
	if indent <= 0 {
		return text
	}
	for i, line := range lines {
		if len(line) >= indent {
			lines[i] = line[indent:]
		}
	}
	return strings.Join(lines, "\n")
}
