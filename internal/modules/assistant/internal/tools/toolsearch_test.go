// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"slices"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// Where the provider loads deferred tools itself, every tool the run may
// load is offered from the start as deferred, by name, after the others;
// find_tools references what it finds, and there is no load_tools or
// call_tool. The index says so.
func TestAProviderWithToolSearchGetsDeferredTools(t *testing.T) {
	t.Parallel()
	set := runToolsFor(t, offersAll{}, chat.AskedByMention, connectors.Offer{Tools: remoteTools("Jira", "jira", 3)}, true)
	offered := Offered(offersAll{}, chat.AskedByMention, set, true)
	if got := specNames(offered); !slices.Equal(got, []string{"read_thread", FindTools, "calendar_events", "jira__tool0", "jira__tool1", "jira__tool2"}) {
		t.Fatalf("offered %v", got)
	}
	for _, s := range offered {
		if s.Deferred != (s.Name != "read_thread" && s.Name != FindTools) {
			t.Errorf("%s deferred %v", s.Name, s.Deferred)
		}
	}
	if _, ok := set[LoadTools]; ok {
		t.Error("load_tools offered with tool search")
	}
	if _, ok := set[CallTool]; ok {
		t.Error("call_tool offered with tool search")
	}
	if note := (Index{}).Note(offersAll{}, chat.AskedByMention, set); !strings.Contains(note, "loads what it finds, and you call those by their names") {
		t.Errorf("index %s", note)
	}
}

// find_tools references the matches the run may load; a later round
// may call them (Loaded), and a reference stands only in find_tools'
// own result that is no error.
func TestFindToolsReferencesWhatItFinds(t *testing.T) {
	t.Parallel()
	set := runToolsFor(t, offersAll{}, chat.AskedByMention, connectors.Offer{Tools: remoteTools("Jira", "jira", 3)}, true)
	tool := set[FindTools]
	p, err := tool.Prepare(t.Context(), &runs.ToolCall{Name: FindTools, Input: map[string]any{"query": "jira"}})
	if err != nil {
		t.Fatal(err)
	}
	p.Loaded = []string{"jira__tool1"}
	out, err := tool.Run(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(out.References, []string{"jira__tool0", "jira__tool2"}) ||
		!strings.Contains(out.Texts[0], `"loaded":["jira__tool0","jira__tool1","jira__tool2"]`) {
		t.Fatalf("references %v, result %s", out.References, out.Texts[0])
	}
	// What goes beside the references holds no connector's words.
	note := `{"found":["jira__tool0","jira__tool1","jira__tool2"],"loaded":["jira__tool0","jira__tool1","jira__tool2"]}`
	if out.RunNote != note || strings.Contains(out.RunNote, "tool number") {
		t.Errorf("run note %s", out.RunNote)
	}
	found := func(id string, isError bool, refs ...string) runs.Turn {
		return runs.Turn{
			Calls:   []runs.ToolCall{{ID: id, Name: FindTools, Input: map[string]any{"query": "jira"}}},
			Results: []runs.ToolResult{{CallID: id, IsError: isError, References: refs}},
		}
	}
	other := runs.Turn{
		Calls:   []runs.ToolCall{{ID: "r", Name: "read_thread"}},
		Results: []runs.ToolResult{{CallID: "r", References: []string{"jira__tool1"}}},
	}
	turns := []runs.Turn{
		found("a", false, "jira__tool2"), found("b", true, "jira__tool0"), other, found("c", false, "jira__tool2", "calendar_events", "read_thread"),
	}
	if got := Loaded(offersAll{}, chat.AskedByMention, set, turns); !slices.Equal(got, []string{"jira__tool2", "calendar_events"}) {
		t.Errorf("loaded %v", got)
	}
}
