// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package composefile

import "go.yaml.in/yaml/v3"

// resolve copies node with its aliases and merge keys (<<) expanded, as
// Compose does within each file before it merges the files: a key the
// mapping names itself wins over a merged one, and of merged ones the
// first. Tags such as !reset stay.
func resolve(node *yaml.Node) *yaml.Node {
	if node.Kind == yaml.AliasNode {
		return resolve(node.Alias)
	}
	out := *node
	out.Anchor = ""
	out.Content = nil
	if node.Kind != yaml.MappingNode {
		for _, child := range node.Content {
			out.Content = append(out.Content, resolve(child))
		}
		return &out
	}
	var merged []*yaml.Node
	for i := 0; i < len(node.Content); i += 2 {
		key, value := node.Content[i], node.Content[i+1]
		if key.Tag != "!!merge" {
			out.Content = append(out.Content, resolve(key), resolve(value))
			continue
		}
		value = resolve(value)
		if value.Kind == yaml.MappingNode {
			merged = append(merged, value)
		} else {
			merged = append(merged, value.Content...)
		}
	}
	for _, source := range merged {
		addMissing(&out, source)
	}
	return &out
}

// addMissing adds the entries of source whose key mapping lacks.
func addMissing(mapping, source *yaml.Node) {
	for i := 0; i < len(source.Content); i += 2 {
		if index(mapping, source.Content[i].Value) < 0 {
			mapping.Content = append(mapping.Content, source.Content[i], source.Content[i+1])
		}
	}
}

// merge lays over on base as `docker compose -f base -f over` does for
// what these files use: mappings merge key by key, sequences append,
// scalars replace, and an entry tagged !reset or !override replaces
// base's whole entry.
func merge(base, over *yaml.Node) *yaml.Node {
	switch {
	case over.Tag == "!reset" || over.Tag == "!override":
		out := *over
		out.Tag = ""
		return &out
	case base.Kind != over.Kind || over.Kind == yaml.ScalarNode:
		return over
	}
	out := *base
	out.Content = append([]*yaml.Node(nil), base.Content...)
	if over.Kind == yaml.SequenceNode {
		out.Content = append(out.Content, over.Content...)
		return &out
	}
	for i := 0; i < len(over.Content); i += 2 {
		key, value := over.Content[i], over.Content[i+1]
		if j := index(&out, key.Value); j >= 0 {
			out.Content[j+1] = merge(out.Content[j+1], value)
		} else {
			out.Content = append(out.Content, key, value)
		}
	}
	return &out
}

func index(mapping *yaml.Node, key string) int {
	for i := 0; i < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return i
		}
	}
	return -1
}
