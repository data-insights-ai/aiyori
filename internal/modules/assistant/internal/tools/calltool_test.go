// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"errors"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// call_tool names the tool it calls; the call it stands for keeps its id,
// so the result answers it. It cannot name itself.
func TestDispatchedIsTheCallOfTheNamedTool(t *testing.T) {
	t.Parallel()
	c := runs.ToolCall{ID: "c1", Name: CallTool, Signature: "sig", Input: map[string]any{"name": "jira__tool1", "input": map[string]any{"key": "A-1"}}}
	got, err := Dispatched(c)
	if err != nil || got.ID != "c1" || got.Name != "jira__tool1" || got.Signature != "sig" || got.Input["key"] != "A-1" {
		t.Fatalf("%+v %v", got, err)
	}
	if in := DispatchInput(got); in["name"] != "jira__tool1" || in["input"].(map[string]any)["key"] != "A-1" {
		t.Errorf("input %v", in)
	}
	if got, err := Dispatched(runs.ToolCall{ID: "c2", Name: CallTool, Input: map[string]any{"name": "jira__tool1"}}); err != nil || got.Input == nil {
		t.Errorf("no input %+v %v", got, err)
	}
	for _, in := range []map[string]any{{}, {"name": " "}, {"name": CallTool}, {"name": 3}, {"name": "x", "input": "text"}} {
		if _, err := Dispatched(runs.ToolCall{Name: CallTool, Input: in}); !errors.Is(err, ErrToolInput) {
			t.Errorf("%v: %v", in, err)
		}
	}
}

// The input of a tool loaded on demand is checked against its schema,
// which the provider never saw; the model reads what does not match. A
// schema that refers outside itself loads nothing and calls nothing.
func TestCheckInputChecksTheToolsSchema(t *testing.T) {
	t.Parallel()
	tool := Tool{Spec: runs.ToolSpec{Schema: ObjectSchema(map[string]any{
		"key":   map[string]any{"type": "string"},
		"limit": map[string]any{"type": "integer", "maximum": 10},
	}, "key")}}
	if err := tool.CheckInput(map[string]any{"key": "A-1", "limit": float64(5)}); err != nil {
		t.Errorf("a valid input: %v", err)
	}
	for _, in := range []map[string]any{{}, {"key": 1}, {"key": "A-1", "limit": float64(11)}} {
		// The schema's own URL is no path of the server.
		err := tool.CheckInput(in)
		if err == nil || !strings.Contains(ToolError(err), "does not match the tool's inputSchema") || strings.Contains(ToolError(err), "file:") {
			t.Errorf("%v: %v", in, err)
		}
	}
	for _, schema := range []map[string]any{
		{"$ref": "https://example.com/schema.json"},
		{"$ref": "file:///etc/passwd"},
		{"type": 7},
	} {
		if err := (Tool{Spec: runs.ToolSpec{Schema: schema}}).CheckInput(map[string]any{}); err == nil || !strings.Contains(ToolError(err), "cannot be checked") {
			t.Errorf("%v: %v", schema, err)
		}
	}
	if err := (Tool{}).CheckInput(map[string]any{"any": true}); err != nil {
		t.Errorf("no schema: %v", err)
	}
}
