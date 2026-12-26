// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// between checks that the message id stands after what was posted a
// minute before now and before what is posted a minute later. Read
// positions follow the ids too, so whoever read id has the later message
// as unread.
func (w *world) between(what string, id uuid.UUID) {
	w.t.Helper()
	before, after := chat.MessageIDAt(w.now.Add(-time.Minute), "before"), chat.MessageIDAt(w.now.Add(time.Minute), "after")
	if id.Compare(before) <= 0 || id.Compare(after) >= 0 {
		w.t.Errorf("%s: the question %v does not stand between %v and %v", what, id, before, after)
	}
}

// lastQuestion is the message posted last, of want in all.
func (w *world) lastQuestion(want int) uuid.UUID {
	w.t.Helper()
	posts := w.chat.posted()
	if len(posts) != want {
		w.t.Fatalf("%d messages, want %d: %+v", len(posts), want, posts)
	}
	return posts[want-1].id
}

// takenOver makes to the owner of wf, by disabling and enabling it.
func (w *world) takenOver(wf workflows.Workflow, to uuid.UUID) {
	w.t.Helper()
	w.chat.members[w.channel][to] = chat.RoleOwner
	for _, on := range []bool{false, true} {
		if _, err := w.defs.Update(w.as(to), wf.ID, workflows.Change{Version: wf.Version, Enabled: &on}); err != nil {
			w.t.Fatal(err)
		}
	}
	w.work()
}

// Wherever a call's question is asked, and asked anew long after, it
// stands among the channel's messages by when it was asked.
func TestACallsQuestionStandsWhenItWasAsked(t *testing.T) {
	w, wf, first := callAsks(t)
	w.between("the first", first)

	w.later(5 * time.Hour)
	call := w.tools.calls[w.tools.order[0]]
	call.Digest, call.ChangedAt = "two", w.now
	w.later(time.Hour)
	w.between("the call asks something else", w.lastQuestion(2))

	w.later(5 * time.Hour)
	w.takenOver(wf, w.other)
	w.between("another person's yes counts", w.lastQuestion(3))

	w.later(5 * time.Hour)
	w.takenOver(wf, w.owner)
	again := w.lastQuestion(4)
	w.between("the first person's again", again)

	w.answers(again, w.owner, "a1")
	w.wantRun(wf, workflows.RunSucceeded)
}

// A question closed without an answer, as by a job that knew only an
// older one, is asked again after it was closed.
func TestAClosedQuestionIsAskedAgainNow(t *testing.T) {
	w, wf, first := callAsks(t)
	w.now = w.now.Add(30 * time.Hour)
	if _, err := w.chat.UpdateInteraction(w.as(w.chat.posted()[0].author), first, chat.InteractionChange{Close: true}); err != nil {
		t.Fatal(err)
	}
	w.later(0)
	again := w.lastQuestion(2)
	w.between("asked again", again)
	w.answers(again, w.owner, "a1")
	w.wantRun(wf, workflows.RunSucceeded)
}

// A job that runs again finds its question, whatever was lost and
// although the workflow was changed since.
func TestAJobRunAgainKeepsItsQuestion(t *testing.T) {
	w := newWorld(t)
	w.tools.next = []connectors.CallQuestion{{Group: "mail", Guarded: true, Digest: "one"}}
	wf := w.create(toolFlow)
	started, err := w.runs.Start(w.as(w.member), wf.ID, "Printer")
	if err != nil {
		t.Fatal(err)
	}
	w.store.FailMove = errors.New("the move is lost")
	if err := w.runs.Advance(t.Context(), started.ID); err == nil {
		t.Fatal("the move was not lost")
	}
	w.store.FailMove = nil
	w.now = w.now.Add(2 * time.Hour)
	if _, err := w.defs.Update(w.as(w.owner), wf.ID, workflows.Change{Version: wf.Version, Name: new("Renamed")}); err != nil {
		t.Fatal(err)
	}
	if err := w.runs.Advance(t.Context(), started.ID); err != nil {
		t.Fatal(err)
	}
	w.answers(w.lastQuestion(1), w.owner, "a1")
	w.wantRun(wf, workflows.RunSucceeded)
}

// waitingCall is a run at a call that is about to ask the owner.
func waitingCall(t *testing.T) (*world, workflows.Workflow, uuid.UUID) {
	t.Helper()
	w := newWorld(t)
	w.tools.next = []connectors.CallQuestion{{Group: "mail", Guarded: true, Digest: "one"}}
	wf := w.create(toolFlow)
	started, err := w.runs.Start(w.as(w.member), wf.ID, "Printer")
	if err != nil {
		t.Fatal(err)
	}
	return w, wf, started.ID
}

// advance is one job of the run.
func (w *world) advance(run uuid.UUID) {
	w.t.Helper()
	if err := w.runs.Advance(w.t.Context(), run); err != nil {
		w.t.Fatal(err)
	}
}

// Two jobs that meet at the question ask it once, wherever the second
// comes in.
func TestJobsThatMeetAskOnce(t *testing.T) {
	for name, at := range map[string]func(w *world, second func()){
		"before it is noted":  func(w *world, second func()) { w.tools.titling = second },
		"before it is posted": func(w *world, second func()) { w.chat.posting = second },
	} {
		w, wf, run := waitingCall(t)
		at(w, func() {
			w.now = w.now.Add(time.Second)
			w.advance(run)
		})
		w.advance(run)
		posts := w.chat.posted()
		if len(posts) != 1 {
			t.Fatalf("%s: %d questions", name, len(posts))
		}
		w.answers(posts[0].id, w.owner, "a1")
		w.wantRun(wf, workflows.RunSucceeded)
	}
}

// A job that found no question, and by the time it writes one the call has
// its yes, asks nobody.
func TestAJobBehindTheYesAsksNobody(t *testing.T) {
	w, wf, run := waitingCall(t)
	w.tools.titling = func() {
		w.advance(run)
		w.answers(w.lastQuestion(1), w.owner, "a1")
	}
	w.advance(run)
	w.work()
	w.wantRun(wf, workflows.RunSucceeded)
	if posts := w.chat.posted(); len(posts) != 2 || posts[1].text == posts[0].text || len(w.tools.allowed) != 1 {
		t.Errorf("posts %+v, allowed %v", posts, w.tools.allowed)
	}
	if left, err := w.store.Questions(t.Context(), run, w.call().ID); err != nil || len(left) != 0 {
		t.Errorf("still noted: %v %v", left, err)
	}
}

// An answered question is found again by the job that runs after one that
// was lost, a yes and a no.
func TestAnAnswerOutlivesALostJob(t *testing.T) {
	for action, want := range map[string]workflows.RunState{"a1": workflows.RunSucceeded, "a2": workflows.RunFailed} {
		w, wf, first := callAsks(t)
		if !w.chat.answer(first, w.owner, action, w.now) {
			t.Fatal("the owner could not answer")
		}
		if err := w.runs.Answered(t.Context(), first); err != nil {
			t.Fatal(err)
		}
		w.store.FailMove = errors.New("the move is lost")
		run := w.onlyRun(wf).ID
		if err := w.runs.Advance(t.Context(), run); err == nil {
			t.Fatal("the move was not lost")
		}
		w.store.FailMove = nil
		w.now = w.now.Add(2 * time.Hour)
		w.advance(run)
		w.work()
		w.wantRun(wf, want)
		if n := len(w.chat.posted()); n != map[string]int{"a1": 2, "a2": 1}[action] {
			t.Errorf("%s: %d messages", action, n)
		}
	}
}

// A question retention took is asked again, now.
func TestAQuestionThatIsGoneIsAskedAgain(t *testing.T) {
	w, wf, first := callAsks(t)
	w.chat.remove(first, false)
	w.later(30 * time.Hour)
	again := w.lastQuestion(2)
	w.between("asked again", again)
	w.answers(again, w.owner, "a1")
	w.wantRun(wf, workflows.RunSucceeded)
}

// formerly posts the question of the run's one call as a replica of 0.6.1
// does: under an id in no order, noted before, closing the others.
func (w *world) formerly(run uuid.UUID, others ...uuid.UUID) uuid.UUID {
	w.t.Helper()
	c := w.call()
	id := notify.DerivedID(c.ID, "workflows.callQuestion:"+c.Digest+":0", w.owner)
	asked := workflows.Asked{MessageID: id, RunID: run, EffectID: c.ID, ChannelID: w.channel, CreatedAt: w.now}
	if err := w.store.SetAsked(w.t.Context(), asked, []uuid.UUID{w.owner}); err != nil {
		w.t.Fatal(err)
	}
	poster := w.as(w.chat.posted()[0].author)
	if _, err := w.chat.Post(poster, w.channel, chat.NewMessage{
		ID: id, Markdown: "May it?", Interaction: &chat.NewInteraction{People: []uuid.UUID{w.owner}},
	}); err != nil {
		w.t.Fatal(err)
	}
	for _, other := range others {
		if _, err := w.chat.UpdateInteraction(poster, other, chat.InteractionChange{Close: true}); err != nil {
			w.t.Fatal(err)
		}
		if err := w.store.SetAsked(w.t.Context(), workflows.Asked{MessageID: other, RunID: run, EffectID: c.ID}, nil); err != nil {
			w.t.Fatal(err)
		}
	}
	return id
}

// While 0.6.1 runs beside this release, one of its replicas may ask once
// more in place of our question. That one stays: nobody is asked a third
// time, and its answer counts.
func TestAQuestionOfTheEarlierReleaseCounts(t *testing.T) {
	w, wf, first := callAsks(t)
	old := w.formerly(w.onlyRun(wf).ID, first)
	for range 3 {
		w.later(2 * time.Hour)
	}
	w.lastQuestion(2)
	if w.chat.askOf(old).closed || !w.chat.askOf(first).closed {
		t.Fatalf("closed: the earlier release's %v, ours %v", w.chat.askOf(old).closed, w.chat.askOf(first).closed)
	}
	w.answers(old, w.owner, "a1")
	w.wantRun(wf, workflows.RunSucceeded)
	if len(w.tools.allowed) != 1 {
		t.Errorf("allowed %v", w.tools.allowed)
	}
}

// One open under the earlier release's id closes with its run.
func TestAQuestionOfTheEarlierReleaseCloses(t *testing.T) {
	w, wf, first := callAsks(t)
	run := w.onlyRun(wf).ID
	old := w.formerly(run, first)
	if _, err := w.runs.Cancel(w.as(w.owner), run); err != nil {
		t.Fatal(err)
	}
	if !w.chat.askOf(old).closed {
		t.Error("its question is still open")
	}
}
