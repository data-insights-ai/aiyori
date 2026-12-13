// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package apidocs writes the documentation site's generated pages: the
// API reference from the contract (an index, a page per tag with its
// scopes and a section per operation with examples, the schemas) with the
// site's sidebar for them. A contract that would give an empty section is
// an error, so the site's build fails on it. The mcp module's command
// writes the MCP tools' page with the helpers exported here.
package apidocs

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

// SidebarPath is where a site's sidebar is written, relative to docs/;
// the site's configuration reads it. The site's build regenerates it and
// its pages, which git ignores.
func SidebarPath(name string) string { return ".vitepress/generated/" + name + ".json" }

// Item is an entry of VitePress's sidebar.
type Item struct {
	Text  string `json:"text"`
	Link  string `json:"link,omitzero"`
	Items []Item `json:"items,omitzero"`
}

// Site is one part of the generated pages: its Name ("api", "mcp"), whose
// pages are under reference/<Name>/, by path relative to docs/, and the
// sidebar of those pages, if they have one of their own.
type Site struct {
	Name    string
	Pages   map[string]string
	Sidebar []Item
}

// Build makes the API reference of spec: an index, a page per tag with
// its operations and the schemas, with a sidebar of them.
func Build(spec *openapi3.T) (*Site, error) {
	ops, err := operations(spec)
	if err != nil {
		return nil, err
	}
	s := &Site{Name: "api", Pages: map[string]string{}}
	s.Pages["reference/api/index.md"] = apiIndex(spec, ops)
	s.Pages["reference/api/schemas.md"] = schemasPage(spec)
	byTag := map[string][]operation{}
	for _, o := range ops {
		byTag[o.Tag] = append(byTag[o.Tag], o)
	}
	tags := Item{Text: "Tags"}
	for _, tag := range spec.Tags {
		s.Pages["reference/api/"+tag.Name+".md"] = tagPage(tag, byTag[tag.Name])
		tags.Items = append(tags.Items, Item{Text: tag.Name, Link: "/reference/api/" + tag.Name})
	}
	s.Sidebar = []Item{{Text: "API reference", Link: "/reference/api/"}, tags, {Text: "Schemas", Link: "/reference/api/schemas"}}
	return s, nil
}

func apiIndex(spec *openapi3.T, ops []operation) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# API reference\n\nEvery operation of the contract `api/openapi.yaml`, version %s, under `%s`. "+
		"[Build an agent](../../how-to/build-an-agent.md) explains API keys, scopes and the MCP endpoint.\n\n", spec.Info.Version, BasePath(spec))
	count := map[string]int{}
	for _, o := range ops {
		count[o.Tag]++
	}
	b.WriteString("| Tag | Operations | What it covers |\n|---|---|---|\n")
	for _, t := range spec.Tags {
		fmt.Fprintf(&b, "| [%s](%s.md) | %d | %s |\n", t.Name, t.Name, count[t.Name], Cell(t.Description))
	}
	b.WriteString("\nThe [schemas](schemas.md) page describes every request and answer body. A refused call answers problem details (RFC 9457).\n")
	return b.String()
}

func schemasPage(spec *openapi3.T) string {
	var b strings.Builder
	b.WriteString("# Schemas\n\nThe bodies of the API's requests and answers, from `api/openapi.yaml`.\n\n")
	for _, name := range sortedKeys(spec.Components.Schemas) {
		ref := spec.Components.Schemas[name]
		fmt.Fprintf(&b, "## %s {#%s}\n\n", name, anchor(name))
		if ref.Value == nil {
			continue
		}
		if d := Prose(ref.Value.Description); d != "" {
			b.WriteString(d + "\n\n")
		}
		inline := &openapi3.SchemaRef{Value: ref.Value}
		fmt.Fprintf(&b, "Type: %s\n\n", typeOf(inline, ""))
		properties(&b, ref.Value, "")
	}
	return b.String()
}

// Write replaces what an earlier build wrote of the site under docs,
// reference/<Name>/ and its sidebar, with the site's pages and sidebar,
// if it has one.
func Write(docs string, s *Site) error {
	if docs == "" || s.Name == "" {
		return errors.New("apidocs: no docs directory or no site name")
	}
	for _, g := range []string{path.Join("reference", s.Name), SidebarPath(s.Name)} {
		if err := os.RemoveAll(filepath.Join(docs, filepath.FromSlash(g))); err != nil {
			return err
		}
	}
	for p, content := range s.Pages {
		if err := writeFile(filepath.Join(docs, filepath.FromSlash(p)), []byte(content)); err != nil {
			return err
		}
	}
	if s.Sidebar == nil {
		return nil
	}
	sidebar, err := json.Marshal(s.Sidebar, json.Deterministic(true), jsontext.WithIndent("  "))
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(docs, filepath.FromSlash(SidebarPath(s.Name))), sidebar)
}

func writeFile(name string, content []byte) error {
	if err := os.MkdirAll(filepath.Dir(name), 0o750); err != nil {
		return err
	}
	return os.WriteFile(name, content, 0o600)
}
