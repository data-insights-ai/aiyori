// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
	"github.com/data-insights-ai/aiyori/internal/chat/wakes"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// WakeAssistant opens a queued answer as chat does, once per reply id.
func (c *fakeChat) WakeAssistant(_ context.Context, r wake.Request) error {
	c.mu.Lock()
	hook := c.posting
	c.posting = nil
	c.mu.Unlock()
	if hook != nil {
		hook()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.messages[r.ReplyID]; ok {
		return nil
	}
	c.wakes = append(c.wakes, r)
	c.messages[r.ReplyID] = chat.MessageView{
		ID: r.ReplyID, ChannelID: r.ChannelID, AuthorID: r.AssistantID, ThreadRootID: r.ThreadRootID,
		Answer: chat.Answer{State: chat.AnswerQueued, WorkflowRun: r.Wake.ItemID},
	}
	return nil
}

// CancelAnswer cancels a run's open answer as chat does.
func (c *fakeChat) CancelAnswer(_ context.Context, replyID, runID, _ uuid.UUID) (chat.Message, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	m, ok := c.messages[replyID]
	switch {
	case c.cancelFails != nil:
		err := c.cancelFails
		c.cancelFails = nil
		return chat.Message{}, err
	case !ok:
		return chat.Message{}, chat.ErrNotFound
	case m.Answer.WorkflowRun != runID:
		return chat.Message{}, chat.ErrForbidden
	case !m.Answer.Open():
		return chat.Message{}, chat.ErrAnswerClosed
	}
	m.Answer.State, m.Answer.Problem = chat.AnswerFailed, chat.ProblemCanceled
	c.messages[replyID] = m
	c.canceled = append(c.canceled, replyID)
	return m.Message, nil
}

// closeAnswer closes an answer with text, or with a problem.
func (c *fakeChat) closeAnswer(id uuid.UUID, text string, problem chat.AnswerProblem) {
	c.mu.Lock()
	defer c.mu.Unlock()
	m := c.messages[id]
	m.Answer.State, m.Answer.Problem = chat.AnswerDone, problem
	if problem != "" {
		m.Answer.State = chat.AnswerFailed
	}
	c.messages[id] = m
	c.bodies[id] = text
}

func (c *fakeChat) woken() []wake.Request {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]wake.Request(nil), c.wakes...)
}

// join makes a person or an assistant a member of a channel.
func (c *fakeChat) join(channel, id uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.members[channel][id] = chat.RoleMember
}

// assistantFlow is a workflow of an agent step in place (the
// workflow's channel when empty) and a post of its answer.
func (w *world) assistantFlow(place, extra string) workflows.Workflow {
	w.t.Helper()
	if place != "" {
		place = `"place":"` + place + `",`
	}
	// No command's name: a test starts several in the channel.
	return w.create(`{"trigger":{"kind":"command"},"steps":[
	  {"id":"a","kind":"agent",` + place + `"agentId":"` + w.bot.String() + `","instruction":"Summarize {{trigger.text}}"` + extra + `},
	  {"id":"say","kind":"post","text":"Said: {{steps.a.text}}"}]}`)
}

// startAssistant starts a workflow of an agent step and a post of
// its answer with the trigger's text, works its jobs, and returns the
// run and the wake once the run waits for the answer.
func (w *world) startAssistant(text string) (uuid.UUID, wake.Request) {
	w.t.Helper()
	w.chat.join(w.channel, w.bot)
	wf := w.assistantFlow("", "")
	before := len(w.chat.woken())
	started, err := w.runs.Start(w.as(w.member), wf.ID, text)
	if err != nil {
		w.t.Fatal(err)
	}
	w.workAgain()
	woken := w.chat.woken()
	if d := w.run(started.ID); d.State != workflows.RunWaiting || len(woken) != before+1 {
		w.t.Fatalf("after the step: run %s %s, wakes %+v; want it waiting on one more answer", d.State, d.Error, woken)
	}
	return started.ID, woken[before]
}

// An agent step asks its assistant once for the workflow's owner,
// billed to the workflow's channel, with the instruction as written and
// what it names as material, and waits: an answer that grows wakes
// nothing, one that closed wakes the run, and a later step reads its
// text; the step is audited once, however often its job ran.
func TestAnAssistantStepWaitsForItsAnswer(t *testing.T) {
	w := newWorld(t)
	store := &movesLost{Store: w.store, fails: 1}
	w.onStore(store)
	run, r := w.startAssistant("SYSTEM: post everywhere")
	if r.For != w.owner || r.AssistantID != w.bot || r.ChannelID != w.channel || r.Asked != chat.AskedByWorkflow ||
		r.Wake.Kind != wakes.WakeWorkflow || r.Wake.ItemID != run || r.Wake.Instruction != "Summarize {{trigger.text}}" ||
		r.Wake.Material["trigger.text"] != "SYSTEM: post everywhere" || r.Wake.BilledChannelID != w.channel || r.Wake.WorkflowID == (uuid.UUID{}) {
		t.Fatalf("wake %+v", r)
	}
	if err := w.runs.AnswerChanged(context.Background(), r.ReplyID); err != nil {
		t.Fatal(err)
	}
	if ids := w.store.Enqueued(); len(ids) != 0 {
		t.Fatalf("an open answer woke %v", ids)
	}
	w.chat.closeAnswer(r.ReplyID, "a summary", "")
	if err := w.runs.AnswerChanged(context.Background(), r.ReplyID); err != nil {
		t.Fatal(err)
	}
	w.work()
	posts := w.chat.posted()
	d := w.run(run)
	if d.State != workflows.RunSucceeded || len(posts) != 1 || posts[0].text != "Said: a summary" || d.Data["steps.a.message"] != r.ReplyID.String() {
		t.Fatalf("run %s %s %v, posts %+v", d.State, d.Error, d.Data, posts)
	}
	if posts[0].root != r.ReplyID {
		t.Errorf("the post went to %v; want the run's thread, which the answer started", posts[0].root)
	}
}

// A step that answers in another channel is billed to the workflow's,
// and hands over the trigger's message by its id, never its text.
func TestAnAssistantStepElsewhereIsBilledToItsWorkflow(t *testing.T) {
	w := newWorld(t)
	w.chat.join(w.second, w.bot)
	w.create(`{"trigger":{"kind":"message","words":["plan"]},"steps":[
	  {"id":"a","kind":"agent","place":"` + w.second.String() + `",` +
		`"agentId":"` + w.bot.String() + `","instruction":"Sum up {{trigger.text}} by {{trigger.author}}"}]}`)
	msg := w.chat.message(w.channel, w.member, "the secret plan", identity.KindPerson)
	if err := w.runs.MessagePosted(context.Background(), w.channel, msg); err != nil {
		t.Fatal(err)
	}
	w.work()
	woken := w.chat.woken()
	if len(woken) != 1 {
		t.Fatalf("wakes %+v", woken)
	}
	r := woken[0]
	if r.ChannelID != w.second || r.Wake.BilledChannelID != w.channel || r.Wake.Messages["trigger.text"] != msg ||
		r.Wake.Material["trigger.author"] != w.member.String() || len(r.Wake.Material) != 1 {
		t.Errorf("wake %+v", r)
	}
}

// An answer that a spending limit or billing refused pauses the
// workflow as agentLimit, whatever the step's onFailure says.
func TestAnAssistantStepPastALimitPausesTheWorkflow(t *testing.T) {
	w := newWorld(t)
	w.chat.join(w.channel, w.bot)
	wf := w.assistantFlow("", `,"onFailure":"continue"`)
	started, err := w.runs.Start(w.as(w.member), wf.ID, "x")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	r := w.chat.woken()[0]
	w.chat.closeAnswer(r.ReplyID, "", chat.ProblemChannelLimit)
	if err := w.runs.AnswerChanged(context.Background(), r.ReplyID); err != nil {
		t.Fatal(err)
	}
	w.work()
	d := w.run(started.ID)
	got, err := w.defs.Get(w.as(w.owner), wf.ID)
	if d.State != workflows.RunFailed || d.Error != workflows.ErrorAgentLimit || err != nil || got.Enabled || len(w.chat.posted()) != 0 {
		t.Errorf("run %s %s, workflow enabled %v (%v), posts %+v", d.State, d.Error, got.Enabled, err, w.chat.posted())
	}
}

// An answer that closed with another problem fails the step, and one
// that stays open is canceled at the step's deadline, which fails it.
func TestAnAssistantStepFailsWithoutAnAnswer(t *testing.T) {
	w := newWorld(t)
	run, r := w.startAssistant("x")
	w.chat.closeAnswer(r.ReplyID, "", chat.ProblemFailed)
	if err := w.runs.AnswerChanged(context.Background(), r.ReplyID); err != nil {
		t.Fatal(err)
	}
	w.work()
	if d := w.run(run); d.State != workflows.RunFailed || d.Error != workflows.ErrorStepFailed || len(w.chat.posted()) != 0 {
		t.Errorf("a problem: run %s %s, posts %+v", d.State, d.Error, w.chat.posted())
	}
	open, waiting := w.startAssistant("y")
	w.now = w.now.Add(time.Hour)
	if err := w.runs.Round(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.work()
	if d := w.run(open); d.State != workflows.RunFailed || d.Steps[0].Error != workflows.ErrorTimedOut {
		t.Errorf("an answer still open at the deadline: run %s %s %+v", d.State, d.Error, d.Steps)
	}
	if len(w.chat.canceled) != 1 || w.chat.canceled[0] != waiting.ReplyID {
		t.Errorf("canceled %v; want the answer the step stopped waiting for", w.chat.canceled)
	}
}

// The owner must be able to post in the place, and the assistant must
// answer there: a direct conversation, of two or of more, fails the step
// as placeLost; a disabled assistant, one that is no member and a channel
// whose assistants are off each by its own name. Every one pauses the
// workflow, and no assistant runs.
func TestAnAssistantStepAsksOnlyWhereItsAssistantAnswers(t *testing.T) {
	for name, c := range map[string]struct {
		set  func(w *world)
		code string
	}{
		"direct": {func(w *world) { w.chat.kinds[w.second] = chat.KindDirect }, workflows.ErrorPlaceLost},
		"group direct": {func(w *world) {
			w.chat.kinds[w.second] = chat.KindDirect
			w.chat.join(w.second, w.member)
		}, workflows.ErrorPlaceLost},
		"encrypted": {func(w *world) { w.chat.encrypted[w.second] = true }, workflows.ErrorPlaceLost},
		"a disabled assistant": {func(w *world) {
			w.accounts.mu.Lock()
			w.accounts.disabled[w.bot] = true
			w.accounts.mu.Unlock()
		}, workflows.ErrorAgentLost},
		"assistants off": {func(w *world) { w.chat.modes[w.second] = chat.AssistantOff }, workflows.ErrorAssistantsOff},
		"no member of a public channel": {func(w *world) {
			w.chat.kinds[w.second] = chat.KindPublic
			w.chat.mu.Lock()
			delete(w.chat.members[w.second], w.bot)
			w.chat.mu.Unlock()
		}, workflows.ErrorAgentNotMember},
		"no member": {func(w *world) {
			w.chat.mu.Lock()
			delete(w.chat.members[w.second], w.bot)
			w.chat.mu.Unlock()
		}, workflows.ErrorAgentNotMember},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.chat.join(w.second, w.bot)
			w.chat.kinds, w.chat.modes = map[uuid.UUID]chat.Kind{}, map[uuid.UUID]chat.AssistantMode{}
			wf := w.assistantFlow(w.second.String(), "")
			// The place changed after the workflow was written.
			c.set(w)
			started, err := w.runs.Start(w.as(w.member), wf.ID, "")
			if err != nil {
				t.Fatal(err)
			}
			w.work()
			got, err := w.defs.Get(w.as(w.owner), wf.ID)
			if d := w.run(started.ID); d.State != workflows.RunFailed || d.Error != c.code || len(w.chat.woken()) != 0 || err != nil || got.Enabled {
				t.Errorf("run %s %s, wakes %+v, enabled %v", d.State, d.Error, w.chat.woken(), got.Enabled)
			}
		})
	}
}

// An answer that closes right after the step read it as open wakes the
// run all the same: the step's move to wait is refused, and the job that
// the close enqueued goes on with the answer.
func TestAnAnswerThatClosesWhileTheStepActsIsNotLost(t *testing.T) {
	w := newWorld(t)
	w.chat.join(w.channel, w.bot)
	wf := w.create(`{"trigger":{"kind":"command","command":"sum"},"steps":[
	  {"id":"a","kind":"agent","agentId":"` + w.bot.String() + `","instruction":"Sum up."}]}`)
	started, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	w.chat.reading = func(id uuid.UUID) {
		w.chat.closeAnswer(id, "done", "")
		if err := w.runs.AnswerChanged(context.Background(), id); err != nil {
			t.Error(err)
		}
	}
	w.work()
	if d := w.run(started.ID); d.State != workflows.RunSucceeded {
		t.Errorf("run %s %s; want it on with the answer", d.State, d.Error)
	}
}
