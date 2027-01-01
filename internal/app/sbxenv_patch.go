package app

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"github.com/JLugagne/sandwarden/internal/fleet"
	goccyyaml "github.com/goccy/go-yaml"
	yamlv3 "gopkg.in/yaml.v3"
)

// PatchSbxenvYAML applies form edits to an existing YAML document without
// reserializing untouched sections: comments, ordering, quoting and values the
// user already wrote are preserved. With an empty raw document it generates
// the full sbxenv.yaml from the form.
func (a *App) PatchSbxenvYAML(raw string, form SbxenvForm) (string, error) {
	env, err := sbxenvFromForm(form)
	if err != nil {
		return "", err
	}
	return patchSbxenvYAMLWithEnv(raw, env)
}

// ParseSbxenvYAML validates and parses a manually edited sbxenv.yaml into the
// editor form.
func (a *App) ParseSbxenvYAML(raw string) (SbxenvForm, error) {
	env, err := parseSbxenvBytes([]byte(raw))
	if err != nil {
		return SbxenvForm{}, err
	}
	form := formFromSbxenv(env)
	if _, err := sbxenvFromForm(form); err != nil {
		return SbxenvForm{}, err
	}
	return form, nil
}

// SaveSbxenvRaw validates an edited YAML document and writes it verbatim.
func (a *App) SaveSbxenvRaw(path, raw string) (SbxenvFileView, error) {
	filePath, folder, err := resolveSbxenvFilePath(path)
	if err != nil {
		return SbxenvFileView{}, err
	}
	if strings.TrimSpace(raw) == "" {
		return SbxenvFileView{}, errors.New("sbxenv.yaml content is empty")
	}
	env, err := parseSbxenvBytes([]byte(raw))
	if err != nil {
		return SbxenvFileView{}, fmt.Errorf("parse sbxenv.yaml: %w", err)
	}
	form := formFromSbxenv(env)
	if _, err := sbxenvFromForm(form); err != nil {
		return SbxenvFileView{}, err
	}
	if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
		return SbxenvFileView{}, err
	}
	if err := writeFileAtomic(filePath, []byte(raw)); err != nil {
		return SbxenvFileView{}, fmt.Errorf("write %s: %w", filePath, err)
	}
	return SbxenvFileView{
		Path:     filePath,
		Folder:   folder,
		Exists:   true,
		Raw:      raw,
		Document: form,
	}, nil
}

func patchSbxenvYAMLWithEnv(raw string, env *fleet.Sbxenv) (string, error) {
	generated, err := goccyyaml.Marshal(env)
	if err != nil {
		return "", fmt.Errorf("encode sbxenv.yaml: %w", err)
	}
	if strings.TrimSpace(raw) == "" {
		return string(generated), nil
	}
	var doc yamlv3.Node
	if err := yamlv3.Unmarshal([]byte(raw), &doc); err != nil {
		return "", fmt.Errorf("parse sbxenv.yaml: %w", err)
	}
	root := documentRoot(&doc)
	if root == nil || root.Kind != yamlv3.MappingNode {
		return "", errors.New("sbxenv.yaml root must be a mapping")
	}
	// Compare semantically: parse the raw document into the same normalized
	// shape as the form, so shorthands such as `workspace: .` are not rewritten
	// into their mapping form when untouched.
	baseEnv, err := parseSbxenvBytes([]byte(raw))
	if err != nil {
		return "", fmt.Errorf("parse sbxenv.yaml: %w", err)
	}
	baseEnv, err = sbxenvFromForm(formFromSbxenv(baseEnv))
	if err != nil {
		return "", fmt.Errorf("validate sbxenv.yaml: %w", err)
	}
	baseGenerated, err := goccyyaml.Marshal(baseEnv)
	if err != nil {
		return "", fmt.Errorf("encode current sbxenv.yaml: %w", err)
	}
	var baseMap map[string]any
	if err := yamlv3.Unmarshal(baseGenerated, &baseMap); err != nil {
		return "", fmt.Errorf("decode current sbxenv.yaml: %w", err)
	}
	var newMap map[string]any
	if err := yamlv3.Unmarshal(generated, &newMap); err != nil {
		return "", fmt.Errorf("decode generated sbxenv.yaml: %w", err)
	}
	patchMappingNode(root, baseMap, newMap, "")
	var buf bytes.Buffer
	enc := yamlv3.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return "", fmt.Errorf("encode patched sbxenv.yaml: %w", err)
	}
	return buf.String(), nil
}

func documentRoot(doc *yamlv3.Node) *yamlv3.Node {
	if doc == nil {
		return nil
	}
	if doc.Kind == yamlv3.DocumentNode {
		if len(doc.Content) == 0 {
			return nil
		}
		return doc.Content[0]
	}
	return doc
}

func patchMappingNode(node *yamlv3.Node, baseMap, newMap map[string]any, path string) {
	if node.Kind != yamlv3.MappingNode {
		return
	}
	// Remove keys that disappeared from the form.
	baseKeys := make([]string, 0, len(baseMap))
	for key := range baseMap {
		baseKeys = append(baseKeys, key)
	}
	sort.Strings(baseKeys)
	for _, key := range baseKeys {
		if _, ok := newMap[key]; ok {
			continue
		}
		if idx := mappingKeyIndex(node, key); idx >= 0 {
			node.Content = append(node.Content[:idx], node.Content[idx+2:]...)
		}
	}

	keys := make([]string, 0, len(newMap))
	for key := range newMap {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		newVal := newMap[key]
		baseVal, existed := baseMap[key]
		idx := mappingKeyIndex(node, key)
		if idx >= 0 {
			valueNode := node.Content[idx+1]
			if existed && valuesEqual(path+"."+key, baseVal, newVal) {
				continue
			}
			patchValueNode(valueNode, baseVal, newVal, path+"."+key)
			continue
		}
		keyNode := nodeFromValue(key)
		valueNode := nodeFromValue(newVal)
		node.Content = append(node.Content, keyNode, valueNode)
	}
}

func patchValueNode(node *yamlv3.Node, baseVal, newVal any, path string) {
	oldMap, oldIsMap := baseVal.(map[string]any)
	newMap, newIsMap := newVal.(map[string]any)
	if oldIsMap && newIsMap && node.Kind == yamlv3.MappingNode {
		patchMappingNode(node, oldMap, newMap, path)
		return
	}
	// For a map in new but not old (or a malformed node), build a fresh node
	// and still preserve the old node's comments.
	replaceNodePreservingComments(node, newVal)
}

func replaceNodePreservingComments(node *yamlv3.Node, value any) {
	replacement := nodeFromValue(value)
	if replacement == nil {
		return
	}
	replacement.HeadComment = node.HeadComment
	replacement.LineComment = node.LineComment
	replacement.FootComment = node.FootComment
	if node.Kind == yamlv3.ScalarNode && replacement.Kind == yamlv3.ScalarNode &&
		replacement.Tag == "!!str" && node.Style != 0 {
		// Keep the user's quote/literal style when a string value is changed
		// from the UI.
		if node.Style == yamlv3.DoubleQuotedStyle || node.Style == yamlv3.SingleQuotedStyle ||
			node.Style == yamlv3.LiteralStyle || node.Style == yamlv3.FoldedStyle {
			replacement.Style = node.Style
		}
	}
	*node = *replacement
}

func nodeFromValue(value any) *yamlv3.Node {
	data, err := yamlv3.Marshal(value)
	if err != nil {
		return nil
	}
	var doc yamlv3.Node
	if err := yamlv3.Unmarshal(data, &doc); err != nil {
		return nil
	}
	return documentRoot(&doc)
}

func mappingKeyIndex(node *yamlv3.Node, key string) int {
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return i
		}
	}
	return -1
}

func valuesEqual(key string, a, b any) bool {
	if reflect.DeepEqual(a, b) {
		return true
	}
	if key == ".schemaVersion" || strings.HasSuffix(key, ".schemaVersion") {
		return fmt.Sprint(a) == fmt.Sprint(b)
	}
	return false
}
