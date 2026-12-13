// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// A call through call_tool is the call of the tool it names: these are
// the rules a direct call of a loaded tool passes, held for call_tool.

// audited are the audit's tool calls as tool:outcome, in order.
func (a *rig) audited() []string {
	var out []string
	for _, e := range a.audit.Entries() {
		if tool := e.Details["tool"]; tool != "" {
			out = append(out, tool+":"+e.Details["outcome"])
		}
	}
	return out
}

// A tool loaded in the round that calls it is not loaded yet, and a name
// that is no tool is refused as call_tool: the audit names the tool a
// call names, never a string the model made up.
func TestCallToolRefusesWhatIsNotLoaded(t *testing.T) {
	a := newAnswers(t)
	drive := &driveTools{person: a.adaID}
	a.modules = drive
	j := a.ask(mention(a.helper.ID)+" find the offer", uuid.UUID{})
	a.writer = &assistanttest.Writer{
		Pieces: []string{"I could not."}, Usage: runs.Usage{Model: "claude-sonnet-5-5"},
		Rounds: []assistanttest.Round{{Calls: []runs.ToolCall{
			{ID: "load", Name: "load_tools", Input: map[string]any{"names": []string{"drive_search"}}},
			dispatching("d", "drive_search", map[string]any{"query": "offer"}),
			dispatching("x", "made up "+strings.Repeat("x", 500), map[string]any{}),
		}}},
	}
	a.answer(j)
	results := a.writer.Calls()[1].Turns[0].Results
	if len(drive.called) != 0 || !results[1].IsError || !strings.Contains(results[1].Content, "not loaded") ||
		!strings.Contains(results[2].Content, "no such tool") {
		t.Fatalf("results %+v, %d module calls", results, len(drive.called))
	}
	if got := a.audited(); !slices.Equal(got, []string{"load_tools:called", "drive_search:unknown", "call_tool:failed"}) {
		t.Errorf("audited %v", got)
	}
}

// A rule that denies the real tool denies its call through call_tool.
func TestADenyRuleOnTheToolDeniesItsCallTool(t *testing.T) {
	a := newAnswers(t)
	drive := &driveTools{person: a.adaID}
	a.modules = drive
	// On the target, so the tool stays offered and the rule fires on its call.
	h := hooks.Hook{
		ID: uuid.NewV7(), Scope: hooks.ScopeOrganization, Name: "not drive", Action: hooks.ActionDeny, Targets: []string{"tools/drive_read"},
		Mode: hooks.ModeActive, CreatedAt: a.now,
	}
	if err := a.rules.InsertHook(t.Context(), h, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	j := a.ask(mention(a.helper.ID)+" read the offer", uuid.UUID{})
	a.writer = &assistanttest.Writer{
		Pieces: []string{"I may not."}, Usage: runs.Usage{Model: "claude-sonnet-5-5"},
		Rounds: []assistanttest.Round{loading("drive_read"), {Calls: []runs.ToolCall{dispatching("d", "drive_read", map[string]any{"fileId": "doc"})}}},
	}
	a.answer(j)
	calls := a.writer.Calls()
	if r := calls[len(calls)-1].Turns[1].Results[0]; len(drive.called) != 0 || !r.IsError || !strings.Contains(r.Content, "does not allow") {
		t.Fatalf("result %+v, %d module calls", r, len(drive.called))
	}
	if got := a.audited(); !slices.Contains(got, "drive_read:denied") {
		t.Errorf("audited %v", got)
	}
}

// A writing tool asks first unless a proceed rule names it: one naming
// call_tool lifts nothing, as rules see the tool it calls; one naming the
// tool lets it run; but after a tool result the model read, a tool that
// sends (ConfirmAfterResult) goes to the judge, which a scripted writer
// does not satisfy, so it asks.
func TestCallToolConfirmsAsTheToolItCalls(t *testing.T) {
	create := dispatching("w", "drive_create_file", map[string]any{"name": "Minutes", "kind": "document"})
	for name, tc := range map[string]struct {
		proceed []string
		rounds  []assistanttest.Round
		asks    bool
	}{
		"proceed naming call_tool": {[]string{"call_tool"}, []assistanttest.Round{loading("drive_create_file"), {Calls: []runs.ToolCall{create}}}, true},
		"proceed naming the tool":  {[]string{"drive_create_file"}, []assistanttest.Round{loading("drive_create_file"), {Calls: []runs.ToolCall{create}}}, false},
		"after a result": {[]string{"drive_create_file"}, []assistanttest.Round{
			loading("drive_read", "drive_create_file"),
			{Calls: []runs.ToolCall{dispatching("r", "drive_read", map[string]any{"fileId": "doc"})}},
			{Calls: []runs.ToolCall{create}},
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAnswers(t)
			drive := &driveTools{person: a.adaID, writes: true}
			a.modules = drive
			if len(tc.proceed) > 0 {
				a.trust(hooks.ScopeOrganization, uuid.UUID{}, runs.LevelTool, tc.proceed...)
			}
			j := a.ask(mention(a.helper.ID)+" create the minutes", uuid.UUID{})
			a.writer = &assistanttest.Writer{Pieces: []string{"Done."}, Usage: runs.Usage{Model: "claude-sonnet-5-5"}, Rounds: tc.rounds}
			a.answer(j)
			pending, err := a.decider().Confirmations(a.ada)
			if err != nil {
				t.Fatal(err)
			}
			asked := len(pending) == 1 && pending[0].Call.Name == "drive_create_file"
			if asked != tc.asks || !tc.asks && len(pending) != 0 {
				t.Errorf("pending %+v, want asked %v", pending, tc.asks)
			}
			if got := a.audited(); slices.Contains(got, "call_tool:called") {
				t.Errorf("audited %v", got)
			}
		})
	}
}

// call_tool spends the run's tool calls as the tool it calls; past the
// limit its call is refused and audited as that tool.
func TestCallToolSpendsTheToolCalls(t *testing.T) {
	a := newAnswers(t)
	a.limits.MaxToolCalls = 1
	drive := &driveTools{person: a.adaID}
	a.modules = drive
	j := a.ask(mention(a.helper.ID)+" read both", uuid.UUID{})
	a.writer = &assistanttest.Writer{
		Pieces: []string{"One."}, Usage: runs.Usage{Model: "claude-sonnet-5-5"},
		Rounds: []assistanttest.Round{
			loading("drive_read"),
			{Calls: []runs.ToolCall{dispatching("1", "drive_read", map[string]any{"fileId": "a"})}},
			{Calls: []runs.ToolCall{dispatching("2", "drive_read", map[string]any{"fileId": "b"})}},
			{Pieces: []string{"One."}, Calls: []runs.ToolCall{dispatching("3", "drive_read", map[string]any{"fileId": "b"})}},
		},
	}
	a.answer(j)
	calls := a.writer.Calls()
	if len(drive.called) != 1 || !calls[2].NoMoreTools {
		t.Fatalf("%d module calls, %d model calls", len(drive.called), len(calls))
	}
	if got := a.audited(); !slices.Equal(got, []string{"load_tools:called", "drive_read:called", "drive_read:limited", "drive_read:limited"}) {
		t.Errorf("audited %v", got)
	}
}
