// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying

// What a part says, apart from where it is and who it is for: applying
// keeps its hash, and updating compares it with what is there now
// (docs/explanation/templates.md, "Applied templates").

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"maps"
	"slices"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
)

// Content is what a part says, in the fields its kind has. Labels, members
// and guests are no part of a channel's: people change them as they work
// in it.
type Content struct {
	Name         string            `json:"name,omitempty"`
	Topic        string            `json:"topic,omitempty"`
	Instructions string            `json:"instructions,omitempty"`
	Definition   any               `json:"definition,omitempty"`
	Files        []File            `json:"files,omitempty"`
	Columns      []datasets.Column `json:"columns,omitempty"`
	Key          string            `json:"key,omitempty"`
	Title        string            `json:"title,omitempty"`
	Markdown     string            `json:"markdown,omitempty"`
}

// contentOf is what the rendered fields of a part of kind say, as its
// owner keeps it: names and instructions trimmed, a channel's name in its
// form.
func contentOf(kind string, fields map[string]any) Content {
	text := func(name string) string { s, _ := fields[name].(string); return strings.TrimSpace(s) }
	switch kind {
	case definition.KindAgent:
		return Content{Name: text("displayName"), Instructions: text("instructions")}
	case definition.KindChannel:
		name, err := chat.NormalizeChannelName(text("name"))
		if err != nil {
			name = text("name") // its own operation refuses it
		}
		return Content{Name: name, Topic: text("topic")}
	case definition.KindWorkflow:
		return Content{Name: text("name"), Definition: fields["definition"]}
	case definition.KindDataSet:
		in := definition.DataSetOf(fields)
		return Content{Name: text("name"), Columns: in.Columns, Key: in.Key}
	case definition.KindSkill:
		return Content{Files: sortedFiles(unfolded(filesOf(fields)))}
	case definition.KindDocument:
		in, _ := definition.DocumentOf(fields)
		return Content{Title: strings.TrimSpace(in.Title), Markdown: in.Markdown}
	}
	return Content{}
}

// filesOf are a rendered skill part's files by path.
func filesOf(fields map[string]any) map[string][]byte {
	items, _ := fields["files"].([]any)
	out := make(map[string][]byte, len(items))
	for _, item := range items {
		m, _ := item.(map[string]any)
		path, _ := m["path"].(string)
		content, _ := m["content"].(string)
		out[path] = []byte(content)
	}
	return out
}

// unfolded are files without the folder that holds them all, which the
// skill format takes off.
func unfolded(files map[string][]byte) map[string][]byte {
	folder := ""
	for path := range files {
		first, _, nested := strings.Cut(path, "/")
		if !nested || folder != "" && first != folder {
			return files
		}
		folder = first
	}
	out := make(map[string][]byte, len(files))
	for path, content := range files {
		out[strings.TrimPrefix(path, folder+"/")] = content
	}
	return out
}

// sortedFiles are files by path, as text: a file someone uploaded that is
// none reads with its other bytes replaced, and so never as written.
func sortedFiles(files map[string][]byte) []File {
	out := make([]File, 0, len(files))
	for _, path := range slices.Sorted(maps.Keys(files)) {
		out = append(out, File{Path: path, Content: strings.ToValidUTF8(string(files[path]), "\uFFFD")})
	}
	return out
}

// hashOf is the hash of a part's content as written.
func hashOf(v any) string {
	raw, err := json.Marshal(v, json.Deterministic(true))
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// writtenAs reports whether now is what applying wrote, by the part's
// hash. Rows of 0.6.0 and before hold the hash of the rendered fields
// instead of their content: there fields, the new version's, stand for
// the old ones with now's text in them, each field as rendered where it
// says what now does.
func writtenAs(hash, kind string, now Content, fields map[string]any) bool {
	if hash == hashOf(now) {
		return true
	}
	next, old := contentOf(kind, fields), maps.Clone(fields)
	put := func(field, was, is string) {
		if _, there := fields[field]; there && was != is {
			old[field] = is
		}
	}
	switch kind {
	case definition.KindAgent:
		put("displayName", next.Name, now.Name)
		put("instructions", next.Instructions, now.Instructions)
	case definition.KindChannel:
		delete(old, "guests")
		put("name", next.Name, now.Name)
		put("topic", next.Topic, now.Topic)
	case definition.KindWorkflow:
		old["name"], old["definition"] = now.Name, now.Definition
	case definition.KindDataSet:
		put("name", next.Name, now.Name)
		old["columns"] = columnFields(now.Columns)
	case definition.KindSkill:
		old["files"] = fileFields(fields, now.Files)
	}
	return hash == hashOf(old)
}

// columnFields are columns as a definition writes them.
func columnFields(columns []datasets.Column) []any {
	out := make([]any, len(columns))
	for i, c := range columns {
		out[i] = map[string]any{"name": c.Name, "type": string(c.Type)}
	}
	return out
}

// fileFields are files as a definition writes them, in the order fields
// has them.
func fileFields(fields map[string]any, files []File) []any {
	items, _ := fields["files"].([]any)
	at := func(path string) int {
		return slices.IndexFunc(items, func(item any) bool { m, _ := item.(map[string]any); return m["path"] == path })
	}
	sorted := slices.Clone(files)
	slices.SortStableFunc(sorted, func(a, b File) int { return at(a.Path) - at(b.Path) })
	out := make([]any, len(sorted))
	for i, f := range sorted {
		out[i] = map[string]any{"path": f.Path, "content": f.Content}
	}
	return out
}
