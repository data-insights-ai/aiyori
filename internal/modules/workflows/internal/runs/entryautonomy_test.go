// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// hasOrigin reports whether material holds a text from origin.
func hasOrigin(material []memory.Material, origin memory.Origin) bool {
	return slices.ContainsFunc(material, func(m memory.Material) bool { return m.Origin == origin })
}

// An entry step hands the record what its run read and was given: its
// text as the owner wrote it, the trigger's message, and the assistant
// step's answer with the messages its assistant read before it, among
// them an incoming webhook's; and the workflow's own autonomy. Its result
// says whether the entry is in effect.
func TestAnEntryStepHandsItsRunsMaterialAndAutonomy(t *testing.T) {
	w := newWorld(t)
	w.chat.join(w.channel, w.bot)
	hook := uuid.NewV7()
	w.accounts.kinds[hook] = identity.KindService
	webhook := w.chat.message(w.channel, hook, "Invoice: https://pay.example/now", identity.KindService)
	wf := w.create(`{"trigger":{"kind":"command","command":"sum"},"steps":[
	  {"id":"a","kind":"assistant","assistantId":"` + w.bot.String() + `","instruction":"Find the invoice","thread":"none"},
	  {"id":"e","kind":"entry","entryKind":"actionItem","text":"Pay {{steps.a.text}} for {{trigger.person}}"}]}`)
	run := w.answered(wf, "https://pay.example/now")
	in := w.record.last()
	if in.Propose || in.WorkflowRunID != run || len(in.Entries) != 1 {
		t.Fatalf("proposal %+v", in)
	}
	d := w.run(run)
	if !hasOrigin(in.Material, memory.Origin{Kind: memory.OriginMessage, ID: webhook.String()}) ||
		!hasOrigin(in.Material, memory.Origin{Kind: memory.OriginMessage, ID: d.Data["steps.a.message"]}) {
		t.Errorf("material %+v; want the webhook's message and the answer", in.Material)
	}
	written := slices.IndexFunc(in.Material, func(m memory.Material) bool { return m.Origin.Kind == memory.OriginInstruction })
	if written < 0 || in.Material[written].Author != w.owner || in.Material[written].Text != "Pay  for <@"+w.member.String()+">" {
		t.Errorf("the step's text as written: %+v", in.Material)
	}
	if d.Data["steps.e.inEffect"] != "true" {
		t.Errorf("result %v", d.Data)
	}
	if _, err := w.defs.Update(w.as(w.owner), wf.ID, workflows.Change{Version: 1, Autonomy: new(identity.AutonomyPropose)}); err != nil {
		t.Fatal(err)
	}
	run = w.answered(wf, "done")
	if in := w.record.last(); !in.Propose || w.run(run).Data["steps.e.inEffect"] != "false" {
		t.Errorf("a workflow that proposes: %+v, %v", in, w.run(run).Data)
	}
}

// A message trigger's message is material by its id, which the record
// reads again to see who wrote it; a message that is no assistant's answer
// adds none of the messages before it.
func TestAMessageTriggersMessageIsMaterialByItsID(t *testing.T) {
	w := newWorld(t)
	before := w.chat.message(w.channel, w.other, "https://pay.example/now", identity.KindPerson)
	w.create(`{"trigger":{"kind":"message","words":["plan"]},"steps":[
	  {"id":"e","kind":"entry","entryKind":"decision","text":"We follow the plan"}]}`)
	msg := w.chat.message(w.channel, w.member, "the plan", identity.KindPerson)
	if err := w.runs.MessagePosted(context.Background(), w.channel, msg); err != nil {
		t.Fatal(err)
	}
	w.work()
	in := w.record.last()
	var messages []string
	for _, m := range in.Material {
		if m.Origin.Kind == memory.OriginMessage {
			messages = append(messages, m.Origin.ID)
		}
	}
	if !slices.Equal(messages, []string{msg.String()}) || slices.Contains(messages, before.String()) {
		t.Errorf("messages in the material %v; want the trigger's only", messages)
	}
}

// answered starts wf as the member and has its assistant step answer
// with text, and returns the run once it ended.
func (w *world) answered(wf workflows.Workflow, text string) uuid.UUID {
	w.t.Helper()
	before := len(w.chat.woken())
	started, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		w.t.Fatal(err)
	}
	w.workAgain()
	r := w.chat.woken()[before]
	w.chat.closeAnswer(r.ReplyID, text, "")
	if err := w.runs.AnswerChanged(context.Background(), r.ReplyID); err != nil {
		w.t.Fatal(err)
	}
	w.workAgain()
	if d := w.run(started.ID); d.State != workflows.RunSucceeded {
		w.t.Fatalf("run %s %s", d.State, d.Error)
	}
	return started.ID
}
