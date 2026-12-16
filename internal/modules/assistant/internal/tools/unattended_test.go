// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// marks is a chain that offers every tool and has a trust rule marked
// "also unattended" for the tools it names.
type marks struct {
	runs.Chain
	tools []string
}

func (marks) Offers(string) bool            { return true }
func (m marks) Unattended(tool string) bool { return slices.Contains(m.tools, tool) }

// A workflow's step, which nobody waits on, is offered a writing tool only
// where a trust rule marked "also unattended" names it, built in or a
// connector's to load; an observer's answer and an event rule's run never
// are, whatever rule there is.
func TestAWorkflowsStepGetsOnlyTheWritingToolsARuleLetsRunUnattended(t *testing.T) {
	t.Parallel()
	set := map[string]Tool{
		"read_thread": {Spec: runs.ToolSpec{Name: "read_thread"}},
		"react":       {Spec: runs.ToolSpec{Name: "react"}, Writes: true},
		ProposeTool:   {Spec: runs.ToolSpec{Name: ProposeTool}},
	}
	chain := marks{tools: []string{"react", "jira__tool0"}}
	for asked, want := range map[chat.Asking][]string{
		chat.AskedByWorkflow:  {"read_thread", "react", ProposeTool},
		chat.AskedByEventRule: {"read_thread", ProposeTool},
		chat.AskedByObserver:  {"read_thread", ProposeTool},
	} {
		if got := specNames(Offered(chain, asked, set, false)); !slices.Equal(got, want) {
			t.Errorf("%s: offered %v; want %v", asked, got, want)
		}
	}
	if got := specNames(Offered(marks{}, chat.AskedByWorkflow, set, false)); slices.Contains(got, "react") {
		t.Errorf("without a rule: offered %v", got)
	}

	jira := remoteTools("Jira", "jira", 2)
	jira[0].Writes, jira[1].Writes = true, true
	turns := []runs.Turn{loads("a", "jira__tool0", "jira__tool1")}
	step := runTools(t, chain, chat.AskedByWorkflow, connectors.Offer{Tools: jira})
	if loaded := Loaded(chain, chat.AskedByWorkflow, step, turns); !slices.Equal(loaded, []string{"jira__tool0"}) {
		t.Errorf("a workflow's step loaded %v", loaded)
	}
	rule := runTools(t, chain, chat.AskedByEventRule, connectors.Offer{Tools: jira})
	if loaded := Loaded(chain, chat.AskedByEventRule, rule, turns); len(loaded) != 0 {
		t.Errorf("an event rule's run loaded %v", loaded)
	}
}

// No run nobody asked for gets the tools that act later, whatever rule
// is marked "also unattended": a workflow's step acts now or not at all.
func TestARunNobodyAskedForSetsNothingForLater(t *testing.T) {
	t.Parallel()
	kit := NewKit(KitPorts{Later: struct{ Later }{}, Reminders: struct{ Reminders }{}})
	for _, asked := range []chat.Asking{chat.AskedByWorkflow, chat.AskedByEventRule, chat.AskedByObserver} {
		set := map[string]Tool{}
		c := kit.WithLater(t.Context(), chat.AnswerJob{Asked: asked, AssistantID: uuid.NewV7(), ChannelID: uuid.NewV7()}, runs.Call{}, set)
		if len(set) != 0 || c.System != "" {
			t.Errorf("%s: tools %v, rules %q", asked, specNames(Offered(marks{}, asked, set, false)), c.System)
		}
	}
	set := map[string]Tool{}
	kit.WithLater(t.Context(), chat.AnswerJob{Asked: chat.AskedByMention, AssistantID: uuid.NewV7(), ChannelID: uuid.NewV7()}, runs.Call{}, set)
	if _, ok := set[createReminderTool]; !ok {
		t.Errorf("a mention's run has no reminder: %v", set)
	}
}
