// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package trust

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// The destination check compares whole values: a host or an address
// inside a longer one is new, as is a link's host when the person wrote
// another; a URL only a result names is new, a reply's thread never known.
func TestTheDestinationCheckComparesWholeValues(t *testing.T) {
	words := []string{"Read notevil.com and evil.com.au, mail nn@example.com and bob@Example.ORG, see 1AbC"}
	got := Known([]runs.Destination{
		{Kind: "host", Value: "evil.com"},
		{Kind: "host", Value: "notevil.com"},
		{Kind: "mail", Value: "n@example.com"},
		{Kind: "mail", Value: "bob@example.org"},
		{Kind: "host", Value: "evil.example", Raw: "https://evil.example/x?leak"},
		{Kind: "host", Value: "evil.example", Raw: "https://evil.example/x"},
		{Kind: "folder", Value: "1AbC"},
		{Kind: "folder", Value: "1Ab"},
		{Kind: "thread", Value: "1AbC"},
	}, words)
	want := []bool{false, true, false, true, false, false, true, false, false}
	for i, d := range got {
		if d.Known != want[i] {
			t.Errorf("%s:%s (%s) known %v", d.Kind, d.Value, d.Raw, d.Known)
		}
	}
}

// A call after a tool result is tainted by that tool, a call_tool call's
// by the tool it named; the loaders' results taint nothing.
func TestTaintNamesTheToolsWhoseResultsTheModelRead(t *testing.T) {
	turns := []runs.Turn{{
		Calls: []runs.ToolCall{
			{ID: "1", Name: "find_tools"}, {ID: "2", Name: "call_tool", Input: map[string]any{"name": "drive_read", "input": map[string]any{}}},
			{ID: "3", Name: "read_file"},
		},
		Results: []runs.ToolResult{{CallID: "1"}, {CallID: "2"}, {CallID: "3"}, {CallID: "4"}},
	}}
	got := Taint(turns)
	want := []string{"drive_read", "read_file", "unknown"}
	if len(got) != len(want) {
		t.Fatalf("taint %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("taint %v, want %v", got, want)
		}
	}
}
