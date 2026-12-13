// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mcpdocs

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/apidocs"
	"github.com/data-insights-ai/aiyori/internal/modules/mcp/internal/httpapi"
)

// Tool is an MCP task tool as the endpoint's tools/list shows it to a key
// that may call everything, with the operations it calls (Needs; none for
// call_api and describe_api, which reach any).
type Tool struct {
	Name         string         `json:"name"`
	Title        string         `json:"title"`
	Description  string         `json:"description"`
	InputSchema  jsontext.Value `json:"inputSchema"`
	OutputSchema jsontext.Value `json:"outputSchema,omitempty"`
	Annotations  struct {
		Title       string `json:"title"`
		ReadOnly    bool   `json:"readOnlyHint"`
		Destructive bool   `json:"destructiveHint"`
		Idempotent  bool   `json:"idempotentHint"`
		OpenWorld   bool   `json:"openWorldHint"`
	} `json:"annotations"`
	Needs []string `json:"-"`
}

// inputSchema is what a tool page shows of a tool's JSON Schema.
type inputSchema struct {
	Properties map[string]struct {
		Type        any    `json:"type"`
		Description string `json:"description"`
	} `json:"properties"`
	Required []string `json:"required"`
}

// toolSection is an MCP tool's section of the tools' page, under the
// anchor of its name; ops maps an operation's name to its tag, for the
// links to the operations it calls.
func toolSection(t Tool, ops map[string]string) (string, error) {
	if strings.TrimSpace(t.Description) == "" {
		return "", fmt.Errorf("MCP tool %s: has no description", t.Name)
	}
	var in inputSchema
	if err := json.Unmarshal(t.InputSchema, &in); err != nil {
		return "", fmt.Errorf("MCP tool %s: input schema: %w", t.Name, err)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "## %s {#%s}\n\n%s\n\n%s\n\n", t.Name, t.Name, apidocs.Prose(title(t)), apidocs.Prose(t.Description))
	fmt.Fprintf(&b, "- Changes: %s\n", changes(t))
	if len(t.Needs) > 0 {
		links := make([]string, len(t.Needs))
		for i, n := range t.Needs {
			links[i] = fmt.Sprintf("[%s](../api/%s.md#%s)", n, ops[n], n)
		}
		fmt.Fprintf(&b, "- Calls: %s; a key sees the tool only when it may call each of them\n", strings.Join(links, ", "))
	}
	b.WriteString("\n### Arguments\n\n")
	if len(in.Properties) == 0 {
		b.WriteString("None.\n")
		return b.String(), nil
	}
	required := map[string]bool{}
	for _, r := range in.Required {
		required[r] = true
	}
	b.WriteString("| Argument | Type | Required | Description |\n|---|---|---|---|\n")
	for _, name := range slices.Sorted(maps.Keys(in.Properties)) {
		p := in.Properties[name]
		fmt.Fprintf(&b, "| `%s` | %s | %s | %s |\n", name, jsonType(p.Type), apidocs.YesNo(required[name]), apidocs.Cell(p.Description))
	}
	return b.String(), nil
}

func changes(t Tool) string {
	a := t.Annotations
	switch {
	case a.ReadOnly:
		return "nothing; it only reads"
	case a.Destructive && a.OpenWorld:
		return "whatever the operation it calls changes, deletions and calls outside Aiyori included"
	case a.Destructive:
		return "deletes for good"
	case a.Idempotent:
		return "yes; calling it twice has the effect of once"
	}
	return "yes"
}

// jsonType is a JSON Schema type: a name or a list of names.
func jsonType(t any) string {
	switch v := t.(type) {
	case string:
		return v
	case []any:
		names := make([]string, len(v))
		for i, n := range v {
			names[i] = fmt.Sprint(n)
		}
		return strings.Join(names, " or ")
	}
	return "any"
}

// toolsIndex starts the tools' page with a table of them. The outline
// shows only the tools, not each one's arguments.
func toolsIndex(b *strings.Builder, tools []Tool) {
	b.WriteString("---\noutline: 2\n---\n\n# MCP tools\n\n" +
		"The tools of the MCP endpoint `POST " + httpapi.Path + "`, as `tools/list` shows them to a key that may call every operation; " +
		"a key sees only the tools whose operations it may call. " +
		"[Build an agent](../../how-to/build-an-agent.md) explains how to connect.\n\n")
	b.WriteString("| Tool | Title |\n|---|---|\n")
	for _, t := range tools {
		fmt.Fprintf(b, "| [%s](#%s) | %s |\n", t.Name, t.Name, apidocs.Cell(title(t)))
	}
	b.WriteString("\n")
}

// title is a tool's title, which the SDK puts in the tool or its hints.
func title(t Tool) string { return cmp.Or(t.Title, t.Annotations.Title) }

// site is the MCP tools' page, reference/mcp/index.md, with a section per
// tool, as the API reference has one page per tag; the pages for
// developers' sidebar links it. ops maps an operation's name to its tag,
// for the links to the operations a tool calls. A tool without a
// description fails it.
func site(tools []Tool, ops map[string]string) (*apidocs.Site, error) {
	var b strings.Builder
	toolsIndex(&b, tools)
	var errs []error
	for _, t := range tools {
		section, err := toolSection(t, ops)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		b.WriteString(section + "\n")
	}
	return &apidocs.Site{Name: "mcp", Pages: map[string]string{"reference/mcp/index.md": b.String()}}, errors.Join(errs...)
}
