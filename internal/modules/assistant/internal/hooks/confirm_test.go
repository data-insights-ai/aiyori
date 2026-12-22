// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package hooks

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// A call that must be confirmed (schedule_task) asks the person under
// every trust rule, the broadest of the organization's too, until they
// said yes.
func TestNoTrustRuleLiftsACallThatMustBeConfirmed(t *testing.T) {
	call := runs.HookCall{Tool: "schedule_task", Writes: true, Asks: true, Confirm: true, Group: "workflows", Targets: []string{"channels/c1"}}
	org := trust(ScopeOrganization, "everything", runs.LevelTool)
	org.Tools = []string{"*"}
	mine := trust(ScopePerson, "mine", runs.LevelTool)
	mine.Tools = []string{"schedule_task"}
	lifted := call
	lifted.Confirm = false
	if v := NewChain([]Hook{org}).Request(lifted); v.Outcome != runs.OutcomePass {
		t.Fatalf("the rule lifts nothing at all: %+v", v)
	}
	for name, chain := range map[string]*Chain{"none": NewChain(nil), "organization": NewChain([]Hook{org}), "person": NewChain([]Hook{mine})} {
		v := chain.Request(call)
		if v.Outcome != runs.OutcomeConfirm || v.Ask.Reason != runs.AskAlways || v.Trust != nil {
			t.Errorf("%s: %+v", name, v)
		}
	}
	call.Confirmed = true
	if v := NewChain([]Hook{org}).Request(call); v.Outcome != runs.OutcomePass {
		t.Errorf("confirmed: %+v", v)
	}
}
