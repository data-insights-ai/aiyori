// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// fakeUpkeep keeps the runs asked of it, by id; state is how each stands.
type fakeUpkeep struct {
	docs  *fakeDocuments
	asked []module.UpkeepRun
	ended []uuid.UUID
	state chat.Answer
}

func (f *fakeUpkeep) KeepUp(_ context.Context, r module.UpkeepRun) (chat.Answer, error) {
	if !slices.ContainsFunc(f.asked, func(o module.UpkeepRun) bool { return o.ID == r.ID }) {
		f.asked = append(f.asked, r)
	}
	return f.state, nil
}

func (f *fakeUpkeep) EndUpkeep(_ context.Context, id uuid.UUID) error {
	f.ended = append(f.ended, id)
	return nil
}

func (*fakeUpkeep) ChannelDigest(context.Context, uuid.UUID, uuid.UUID) (module.ChannelDigest, bool, error) {
	return module.ChannelDigest{}, false, nil
}

// keeping gives the world an upkeep in its channel, whose assistant is a
// member, and what runs it.
func (w *world) keeping() (*fakeUpkeep, workflows.Workflow) {
	w.t.Helper()
	docs, _ := w.withDocument()
	f := &fakeUpkeep{docs: docs, state: chat.Answer{State: chat.AnswerWriting}}
	p := w.documentPorts(docs, w.store)
	p.Upkeep = f
	w.runs = engineOn(p)
	w.chat.join(w.channel, w.bot)
	wf, err := w.defs.Create(w.as(w.owner), workflows.Request{
		Scope: workflows.ScopeChannel, ChannelID: w.channel, Name: "Channel upkeep", BuiltIn: workflows.BuiltInUpkeep,
		Definition: []byte(`{"trigger":{"kind":"quiet","quietMinutes":10,"minMessages":1},"steps":[
		  {"id":"upkeep","kind":"agent","agentId":"` + w.bot.String() + `","instruction":"Summarize."}]}`),
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return f, wf
}

// newest is the workflow's newest run.
func (w *world) newest(wf workflows.Workflow) workflows.Run {
	w.t.Helper()
	list := w.runsOf(wf)
	if len(list) == 0 {
		w.t.Fatal("no run")
	}
	return list[0]
}

// A quiet channel's upkeep asks the assistant to keep its record and
// document in place of an answer: nothing is posted, the step looks again
// until the run ended, and the next run reads on from there.
func TestAnUpkeepRunsInPlaceOfAnAnswer(t *testing.T) {
	w := newWorld(t)
	f, wf := w.keeping()
	w.say(w.member, identity.KindPerson)
	w.later(11 * time.Minute)
	first := w.newest(wf)
	if len(f.asked) != 1 || len(w.chat.woken()) != 0 || first.State != workflows.RunWaiting {
		t.Fatalf("asked %+v, woken %v, run %+v", f.asked, w.chat.woken(), first)
	}
	u := f.asked[0]
	if u.AssistantID != w.bot || u.ChannelID != w.channel || u.For != w.owner || u.WorkflowID != wf.ID || u.WorkflowRunID != first.ID || !u.Since.IsZero() {
		t.Errorf("upkeep %+v", u)
	}
	if id, err := u.Document(t.Context()); err != nil || id != f.docs.docs[0].ID {
		t.Errorf("document %v %v", id, err)
	}
	f.state = chat.Answer{State: chat.AnswerDone}
	w.later(time.Minute)
	if r := w.newest(wf); r.State != workflows.RunSucceeded || len(w.texts()) != 0 {
		t.Fatalf("run %+v, posted %v", r, w.texts())
	}
	w.say(w.member, identity.KindPerson)
	w.later(11 * time.Minute)
	if len(f.asked) != 2 || !f.asked[1].Since.Equal(first.CreatedAt) {
		t.Errorf("asked %+v; want one since %v", f.asked, first.CreatedAt)
	}
}

// A channel without a document gets one once the run asks for it, for the
// workflow's owner, and not where automation only proposes or the owner
// may only reply.
func TestAnUpkeepsDocumentIsCreatedOnlyWhenItRuns(t *testing.T) {
	w := newWorld(t)
	f, wf := w.keeping()
	f.docs.docs = nil
	w.say(w.member, identity.KindPerson)
	w.later(11 * time.Minute)
	if len(f.asked) != 1 || len(f.docs.docs) != 0 {
		t.Fatalf("asked %d, documents %v before the run may start", len(f.asked), f.docs.docs)
	}
	w.chat.proposes = map[uuid.UUID]bool{w.channel: true}
	if id, err := f.asked[0].Document(t.Context()); err != nil || id != (uuid.UUID{}) || len(f.docs.docs) != 0 {
		t.Errorf("where automation proposes: %v %v, documents %v", id, err, f.docs.docs)
	}
	w.chat.proposes, w.chat.repliesOnly = nil, true
	id, err := f.asked[0].Document(t.Context())
	if err != nil || id != (uuid.UUID{}) || len(f.docs.docs) != 0 {
		t.Errorf("for an owner who may only reply: %v %v, documents %v", id, err, f.docs.docs)
	}
	w.chat.repliesOnly = false
	id, err = f.asked[0].Document(t.Context())
	if err != nil || len(f.docs.docs) != 1 || id != f.docs.docs[0].ID {
		t.Fatalf("where it acts: %v %v, documents %v", id, err, f.docs.docs)
	}
	if by := f.docs.opened[0]; by.For != w.owner || by.ID != w.newest(wf).ID || by.Cause.WorkflowID != wf.ID || by.Cause.RunDepth != w.newest(wf).Depth {
		t.Errorf("created in the run %+v", by)
	}
	// One that is there is kept for them too: what the run writes in it is
	// a suggestion then.
	w.chat.repliesOnly = true
	if kept, err := f.asked[0].Document(t.Context()); err != nil || kept != id {
		t.Errorf("the document there is: %v %v, want %v", kept, err, id)
	}
}

// An upkeep's problem fails its step as an answer's does.
func TestAnUpkeepThatCannotPayFails(t *testing.T) {
	w := newWorld(t)
	f, wf := w.keeping()
	f.state = chat.Answer{State: chat.AnswerFailed, Problem: chat.ProblemNoAccess}
	w.say(w.member, identity.KindPerson)
	w.later(11 * time.Minute)
	if r := w.newest(wf); r.State != workflows.RunFailed {
		t.Errorf("run %+v", r)
	}
}

// A run that never ends stops with its step's time.
func TestAnUpkeepLostWithItsProcessTimesOut(t *testing.T) {
	w := newWorld(t)
	f, wf := w.keeping()
	w.say(w.member, identity.KindPerson)
	w.later(11 * time.Minute)
	w.later(2 * time.Hour)
	if d := w.run(w.newest(wf).ID); d.State != workflows.RunFailed || d.Steps[0].Error != workflows.ErrorTimedOut || len(f.ended) != 1 {
		t.Errorf("run %+v, ended %v", d, f.ended)
	}
}

// Canceling the run ends the assistant's.
func TestCancelingAnUpkeepEndsTheAssistantsRun(t *testing.T) {
	w := newWorld(t)
	f, wf := w.keeping()
	w.say(w.member, identity.KindPerson)
	w.later(11 * time.Minute)
	if _, err := w.runs.Cancel(w.as(w.owner), w.newest(wf).ID); err != nil {
		t.Fatal(err)
	}
	if len(f.asked) != 1 || !slices.Contains(f.ended, f.asked[0].ID) {
		t.Errorf("ended %v of %+v", f.ended, f.asked)
	}
}

// An encrypted channel has no upkeep: nothing is asked of the assistant,
// however often the round looks, and no document is made.
func TestAnUpkeepLeavesAnEncryptedChannelAlone(t *testing.T) {
	w := newWorld(t)
	f, wf := w.keeping()
	f.docs.docs = nil
	w.say(w.member, identity.KindPerson)
	w.chat.encrypted[w.channel] = true
	for range 3 {
		w.later(11 * time.Minute)
	}
	if len(f.asked) != 0 || len(f.docs.docs) != 0 || len(f.docs.opened) != 0 {
		t.Errorf("asked %+v, documents %+v", f.asked, f.docs.docs)
	}
	list := w.runsOf(wf)
	if len(list) != 1 || list[0].State != workflows.RunFailed || list[0].Error != workflows.ErrorOwnerLost {
		t.Errorf("runs %+v; want one, which paused the upkeep", list)
	}
}
