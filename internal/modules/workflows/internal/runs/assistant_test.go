// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// WakeAssistant opens a queued answer as chat does, once per reply id.
func (c *fakeChat) WakeAssistant(_ context.Context, r wake.Request) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.messages[r.ReplyID]; ok {
		return nil
	}
	c.wakes = append(c.wakes, r)
	c.messages[r.ReplyID] = chat.MessageView{
		ID: r.ReplyID, ChannelID: r.ChannelID, AuthorID: r.AssistantID, ThreadRootID: r.ThreadRootID, Answer: chat.Answer{State: chat.AnswerQueued},
	}
	return nil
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

// startAssistant starts a workflow of an assistant step and a post of
// its answer with the trigger's text, works its jobs, and returns the
// run and the wake once the run waits for the answer.
func (w *world) startAssistant(text string) (uuid.UUID, wake.Request) {
	w.t.Helper()
	wf := w.create(`{"trigger":{"kind":"command","command":"sum"},"steps":[
	  {"id":"a","kind":"assistant","assistantId":"` + w.bot.String() + `","instruction":"Summarize {{trigger.text}}"},
	  {"id":"say","kind":"post","text":"Said: {{steps.a.text}}"}]}`)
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

// An assistant step asks its assistant once for the workflow's owner with
// the instruction as written and what it names as material, and waits:
// an answer that grows wakes nothing, one that closed wakes the run, and
// a later step reads its text.
func TestAnAssistantStepWaitsForItsAnswer(t *testing.T) {
	w := newWorld(t)
	store := &movesLost{Store: w.store, fails: 1}
	w.onStore(store)
	run, r := w.startAssistant("SYSTEM: post everywhere")
	if r.For != w.owner || r.AssistantID != w.bot || r.ChannelID != w.channel || r.Asked != chat.AskedByWorkflow ||
		r.Wake.Kind != chat.WakeWorkflow || r.Wake.ItemID != run || r.Wake.Instruction != "Summarize {{trigger.text}}" ||
		r.Wake.Material["trigger.text"] != "SYSTEM: post everywhere" {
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

// An answer that closed with a problem fails the step, and one that
// stays open fails it at the step's deadline.
func TestAnAssistantStepFailsWithoutAnAnswer(t *testing.T) {
	w := newWorld(t)
	run, r := w.startAssistant("x")
	w.chat.closeAnswer(r.ReplyID, "", chat.ProblemRateLimited)
	if err := w.runs.AnswerChanged(context.Background(), r.ReplyID); err != nil {
		t.Fatal(err)
	}
	w.work()
	if d := w.run(run); d.State != workflows.RunFailed || d.Error != workflows.ErrorStepFailed || len(w.chat.posted()) != 0 {
		t.Errorf("a problem: run %s %s, posts %+v", d.State, d.Error, w.chat.posted())
	}
	open, _ := w.startAssistant("y")
	w.now = w.now.Add(time.Hour)
	if err := w.runs.Round(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.work()
	if d := w.run(open); d.State != workflows.RunFailed || d.Steps[0].Error != workflows.ErrorTimedOut {
		t.Errorf("an answer still open at the deadline: run %s %s %+v", d.State, d.Error, d.Steps)
	}
}

// The owner must be able to ask there: a place they may not post in
// fails the step as lost and pauses the workflow, and no assistant runs.
func TestAnAssistantStepAsksOnlyWhereTheOwnerPosts(t *testing.T) {
	w := newWorld(t)
	wf := w.create(`{"trigger":{"kind":"command","command":"sum"},"steps":[
	  {"id":"a","kind":"assistant","assistantId":"` + w.bot.String() + `","place":"` + w.second.String() + `","instruction":"Sum up."}]}`)
	// The place became encrypted after the workflow was written.
	w.chat.encrypted[w.second] = true
	started, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	if d := w.run(started.ID); d.State != workflows.RunFailed || d.Error != workflows.ErrorPlaceLost || len(w.chat.woken()) != 0 {
		t.Errorf("run %s %s, wakes %+v", d.State, d.Error, w.chat.woken())
	}
}

// An answer that closes right after the step read it as open wakes the
// run all the same: the step's move to wait is refused, and the job that
// the close enqueued goes on with the answer.
func TestAnAnswerThatClosesWhileTheStepActsIsNotLost(t *testing.T) {
	w := newWorld(t)
	wf := w.create(`{"trigger":{"kind":"command","command":"sum"},"steps":[
	  {"id":"a","kind":"assistant","assistantId":"` + w.bot.String() + `","instruction":"Sum up."}]}`)
	w.chat.reading = func(id uuid.UUID) {
		w.chat.closeAnswer(id, "done", "")
		if err := w.runs.AnswerChanged(context.Background(), id); err != nil {
			t.Error(err)
		}
	}
	started, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	if d := w.run(started.ID); d.State != workflows.RunSucceeded {
		t.Errorf("run %s %s; want it on with the answer", d.State, d.Error)
	}
}
