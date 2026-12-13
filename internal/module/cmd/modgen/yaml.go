// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package main

import (
	"bytes"
	"fmt"
	"io/fs"
	"iter"
	"os"

	"go.yaml.in/yaml/v3"
)

// loadMapping reads a YAML file whose document is a mapping.
func loadMapping(root, path string) (*yaml.Node, error) {
	raw, err := readFile(root, path)
	if err != nil {
		return nil, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%s: not a mapping", path)
	}
	return doc.Content[0], nil
}

// value is the value of key in the mapping m, nil when it has none.
func value(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// child is the mapping under key in m, added when m has none.
func child(m *yaml.Node, key string) *yaml.Node {
	if v := value(m, key); v != nil {
		return v
	}
	v := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	m.Content = append(m.Content, scalar(key), v)
	return v
}

func scalar(s string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s}
}

// addPairs appends src's entries to the mapping dst; a key dst holds
// already fails, as two fragments would define the same thing.
func addPairs(dst, src *yaml.Node, where string) error {
	for i := 0; i+1 < len(src.Content); i += 2 {
		key := src.Content[i].Value
		if value(dst, key) != nil {
			return fmt.Errorf("%s: %s is defined twice", where, key)
		}
		dst.Content = append(dst.Content, src.Content[i], src.Content[i+1])
	}
	return nil
}

// pairs yields the keys and values of a mapping.
func pairs(m *yaml.Node) iter.Seq2[string, *yaml.Node] {
	return func(yield func(string, *yaml.Node) bool) {
		if m == nil {
			return
		}
		for i := 0; i+1 < len(m.Content); i += 2 {
			if !yield(m.Content[i].Value, m.Content[i+1]) {
				return
			}
		}
	}
}

// readFile reads name, relative to the repository's root.
func readFile(root, name string) ([]byte, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	return r.ReadFile(name)
}

// writeFile writes name under root unless it holds data already, so a run
// that changes nothing touches no file. Every output is a file of the
// repository, read by people and tools.
func writeFile(root, name string, data []byte) error {
	r, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	if old, err := r.ReadFile(name); err == nil && bytes.Equal(old, data) {
		return nil
	}
	return r.WriteFile(name, data, 0o644)
}

// glob lists the files under root that match pattern, relative to root.
func glob(root, pattern string) ([]string, error) {
	return fs.Glob(os.DirFS(root), pattern)
}
