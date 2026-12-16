// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"context"
	"encoding/json/jsontext"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// mailTools offers the sending of a mail from one person's own account,
// as the api lists it, and records for whom each call ran.
type mailTools struct {
	person uuid.UUID
	sent   []module.AssistantToolContext
}

func (m *mailTools) Tools(_ context.Context, at module.AssistantToolContext) (module.ToolOffer, error) {
	if at.PersonID != m.person {
		return module.ToolOffer{Groups: moduletest.ToolGroups}, nil
	}
	return module.ToolOffer{Groups: moduletest.ToolGroups, Tools: []module.AssistantTool{{
		Name: "my_mail_send", Description: "send a mail", Schema: map[string]any{"type": "object"}, Group: module.ToolGroupMail,
		Writes: true, Sends: true, Destinations: []module.ToolDestination{{Input: "to", Kind: module.DestinationMail}},
	}}}, nil
}

func (m *mailTools) Call(_ context.Context, at module.AssistantToolContext, _ string, _ jsontext.Value, _ uuid.UUID) (module.ToolResult, error) {
	m.sent = append(m.sent, at)
	return module.ToolResult{Text: `{"sent":true}`}, nil
}

func (*mailTools) Recipients(context.Context, module.AssistantToolContext, string, jsontext.Value) ([]string, error) {
	return nil, nil
}

// unattendedRule is Ada's trust rule for mail to ann@example.com, marked
// "also unattended" as marked says.
func (a *rig) unattendedRule(marked bool) {
	a.t.Helper()
	h := hooks.Hook{
		ID: uuid.NewV7(), Scope: hooks.ScopePerson, OwnerID: a.adaID, Name: "ann " + uuid.NewV7().String()[24:], Action: hooks.ActionTrust, Mode: hooks.ModeActive,
		Tools: []string{"my_mail_send"}, Targets: []string{"mail:ann@example.com"}, CreatedBy: a.adaID, CreatedAt: a.now,
		Trust: hooks.Trust{Level: runs.LevelTarget, Unattended: marked},
	}
	if err := a.rules.InsertHook(a.t.Context(), h, assistant.Event{}); err != nil {
		a.t.Fatal(err)
	}
}

// sendFromStep answers a workflow step of Ada's whose model loads the
// mail tool and sends to to, and returns whether the call ran.
func (a *rig) sendFromStep(mail *mailTools, to string) bool {
	a.t.Helper()
	before := len(mail.sent)
	j := a.flowRun(step{place: a.general, billed: a.general, instruction: "Tell Ann the news."})
	a.writer = &assistanttest.Writer{
		Pieces: []string{"Done."}, Usage: runs.Usage{Model: "claude-sonnet-5-5"},
		Rounds: []assistanttest.Round{loading("my_mail_send"), {Calls: []runs.ToolCall{dispatching("m", "my_mail_send", map[string]any{"to": to})}}},
	}
	a.answer(j)
	return len(mail.sent) > before
}

// A workflow's step writes beyond its answer only under a trust rule of
// the workflow's owner marked "also unattended", while the organization
// lets such rules hold, and only to the targets it names; it then acts as
// the owner. Nobody is asked: a call no such rule covers is refused.
func TestAWorkflowsStepWritesOnlyUnderItsOwnersUnattendedRule(t *testing.T) {
	a := newAnswers(t)
	mail := &mailTools{person: a.adaID}
	a.modules = mail
	allows := hooks.DefaultPolicy()
	allows.Unattended = true
	if err := a.rules.SetPolicy(a.t.Context(), allows, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	if a.sendFromStep(mail, "ann@example.com") {
		t.Fatal("sent without a rule")
	}
	a.unattendedRule(false)
	if a.sendFromStep(mail, "ann@example.com") {
		t.Fatal("sent under a rule not marked unattended")
	}
	a.unattendedRule(true)
	if a.sendFromStep(mail, "bob@example.com") {
		t.Error("sent to a target the rule does not name")
	}
	if !a.sendFromStep(mail, "ann@example.com") || mail.sent[0].PersonID != a.adaID {
		t.Fatalf("not sent as Ada under her rule: %+v", mail.sent)
	}
	if err := a.rules.SetPolicy(a.t.Context(), hooks.DefaultPolicy(), assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	if a.sendFromStep(mail, "ann@example.com") {
		t.Error("sent while the organization does not let a person's rule hold unattended")
	}
	if pending, err := a.decider().Confirmations(a.ada); err != nil || len(pending) != 0 {
		t.Errorf("a workflow's step asked %+v, %v", pending, err)
	}
}

// A write that no rule asks about still needs a rule that lifted it in a
// workflow's step: a rule marked "also unattended" that names react but
// no target the reaction has lets it be offered, never run.
func TestAWorkflowsStepWritesNothingNoRuleLifted(t *testing.T) {
	a := newAnswers(t)
	h := hooks.Hook{
		ID: uuid.NewV7(), Scope: hooks.ScopePerson, OwnerID: a.adaID, Name: "react", Action: hooks.ActionTrust, Mode: hooks.ModeActive,
		Tools: []string{"react"}, Targets: []string{"mail:ann@example.com"}, CreatedBy: a.adaID, CreatedAt: a.now,
		Trust: hooks.Trust{Level: runs.LevelTarget, Unattended: true},
	}
	if err := a.rules.InsertHook(a.t.Context(), h, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	allows := hooks.DefaultPolicy()
	allows.Unattended = true
	if err := a.rules.SetPolicy(a.t.Context(), allows, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	m, err := a.chats.Post(a.ada, a.general, chat.NewMessage{Markdown: "news"})
	if err != nil {
		t.Fatal(err)
	}
	j := a.flowRun(step{place: a.general, billed: a.general, instruction: "React to it."})
	calls := a.answerWith(j, runs.ToolCall{ID: "r", Name: "react", Input: map[string]any{"message": m.ID.String(), "emoji": "👍"}})
	if !offersTool(calls[0], "react") {
		t.Fatal("react was not offered under the marked rule")
	}
	// The refusal of a call nobody can be asked about (answering.resultNoAnswer).
	const nobodyToAsk = "The call needs the person's confirmation, which cannot be asked for here."
	r := calls[1].Turns[0].Results[0]
	if !r.IsError || !strings.Contains(r.Content, nobodyToAsk) || a.reacted(m.ID) {
		t.Errorf("the reaction ran: %+v", r)
	}
}
