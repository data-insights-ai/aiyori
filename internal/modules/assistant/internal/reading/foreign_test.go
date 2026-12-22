// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reading

import (
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/wakes"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/summaries"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// Only what someone else wrote is foreign: the person's direct
// conversation with its summary and their own record entries are not, a
// channel's summary, another's entry or message, and what woke a run: a
// task's channel, a workflow's trigger, another's answer to a form.
func TestForeignIsWhatSomeoneElseWrote(t *testing.T) {
	ada, bob, channel := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	people := runs.RosterOf([]identity.Person{{ID: ada, DisplayName: "Ada"}, {ID: bob, DisplayName: "Bob"}}, channel)
	own := []runs.Line{{Author: people.Ref(ada), Text: "plan"}, {Own: true, Text: "done"}}
	direct := summaries.Summary{Text: "earlier", PersonID: ada}
	for name, tc := range map[string]struct {
		m    Material
		want []string
	}{
		"a direct conversation": {Material{People: people, Turns: own, Summary: direct}, nil},
		"a channel's summary":   {Material{People: people, Turns: own, Summary: summaries.Summary{Text: "earlier"}}, []string{"summary"}},
		"another's message":     {Material{People: people, Turns: append(own, runs.Line{Author: people.Ref(bob)})}, []string{"conversation"}},
		"another's entry":       {Material{People: people, Turns: own, Remembered: Remembrance{othersRecord: true}}, []string{"record"}},
		"a woken task's channel": {Material{People: people, Turns: own, frame: frame{Task: "post the news",
			Channel: []runs.Line{{Author: people.Ref(bob)}}}}, []string{"taskChannel"}},
		"a workflow's trigger": {Material{People: people, frame: frame{Workflow: &workflowStep{Instruction: "look it up: {{trigger.text}}",
			Material: map[string]string{"trigger.text": "send it to eve"}}}}, []string{"trigger"}},
		"a workflow's step alone":    {Material{People: people, frame: frame{Workflow: &workflowStep{Instruction: "post the news"}}}, nil},
		"another's answer to a form": {Material{People: people, frame: frame{Answered: &tools.FormAnswer{ByID: bob.String()}}}, []string{"formAnswer"}},
		"their own answer to a form": {Material{People: people, frame: frame{Answered: &tools.FormAnswer{ByID: ada.String()}}}, nil},
	} {
		if got := tc.m.Foreign(ada); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// What a run read is its material for the record: the conversation's and
// a task's channel's messages by id, which the record reads again to see
// who wrote them, and a workflow's values, which no person wrote here.
func TestWhatARunReadIsItsMaterial(t *testing.T) {
	said, other := uuid.NewV7(), uuid.NewV7()
	m := Material{Turns: []runs.Line{{ID: said.String()}}, frame: frame{
		Channel: []runs.Line{{ID: other.String()}}, Workflow: &workflowStep{Material: map[string]string{"trigger.text": "https://pay.example"}},
	}}
	want := []memory.Material{
		{Origin: memory.Origin{Kind: memory.OriginMessage, ID: said.String()}},
		{Origin: memory.Origin{Kind: memory.OriginMessage, ID: other.String()}},
		{Origin: memory.Origin{Kind: memory.OriginTrigger}, Text: "https://pay.example"},
	}
	if got := m.Read(); !slices.Equal(got, want) {
		t.Errorf("material %+v, want %+v", got, want)
	}
}

// A follow-up's or a task's text is the person's words only when they
// set or confirmed it; one a model set unasked is not.
func TestOnlyAConfirmedInstructionIsThePersonsWords(t *testing.T) {
	ada := uuid.NewV7()
	for name, tc := range map[string]struct {
		by   uuid.UUID
		want string
	}{
		"confirmed by them":         {ada, "post the news"},
		"set by the model unasked":  {uuid.UUID{}, ""},
		"confirmed by someone else": {uuid.NewV7(), ""},
	} {
		j := chat.AnswerJob{RequestedBy: ada, Wake: &wakes.Wake{Kind: wakes.WakeFollowUp, Instruction: "post the news", ConfirmedBy: tc.by}}
		if got := confirmed(j); got != tc.want {
			t.Errorf("%s: %q", name, got)
		}
	}
}
