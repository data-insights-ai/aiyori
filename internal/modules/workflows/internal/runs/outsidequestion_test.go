// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"bytes"
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// askSoon is how soon a step asks again where another question waits.
const askSoon = time.Minute

// The question has an id of its own, made as it is posted: under the
// step's effect id the release before finds nothing it could take for the
// answer, and by the effect's time a question that waited to be asked
// would stand above what was posted meanwhile, and count as read.
func TestTheQuestionStandsWhereItWasAsked(t *testing.T) {
	w := newWorld(t)
	var meanwhile uuid.UUID
	w.chat.posting = func() {
		// Someone posts in a later millisecond than the step began.
		for began := uuid.NewV7(); [6]byte(meanwhile[:6]) == [6]byte(began[:6]) || meanwhile == (uuid.UUID{}); {
			meanwhile = uuid.NewV7()
		}
	}
	run, question := w.asksOutside("")
	effect := w.run(run).Steps[0].EffectID
	if question.id[6]>>4 != 7 || bytes.Compare(question.id[:6], meanwhile[:6]) < 0 || question.id == effect {
		t.Errorf("question %v; want a UUIDv7 no earlier than %v, not the effect %v", question.id, meanwhile, effect)
	}
	if call := w.outsideCall(); call.ID != effect || call.MessageID != question.id {
		t.Errorf("call %+v; want the effect's, %v, of the question", call, effect)
	}
}

// Without its question, which retention or an erasure removed, the step
// goes on from the call: it asks nothing again, takes the answer, and still
// ends at its deadline.
func TestAStepOutlivesItsQuestion(t *testing.T) {
	for name, answered := range map[string]bool{"answered": true, "never answered": false} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			run, question := w.asksOutside("")
			w.chat.remove(question.id, false)
			w.now = w.now.Add(lookAgain)
			w.round()
			if d := w.run(run); d.State != workflows.RunWaiting || len(w.chat.posts) != 1 || len(w.outside.asked) != 1 {
				t.Fatalf("run %s %s, asked %d times", d.State, d.Error, len(w.outside.asked))
			}
			if answered {
				// Nobody replies in a thread without its first message: the agent
				// names the call, and the next post starts a thread of its own.
				answer := w.agentNames(w.outsideCall(), "It holds.")
				w.ended(run, workflows.RunSucceeded, "", invocations.OutcomeAnswered)
				last := w.chat.posts[len(w.chat.posts)-1]
				if got := w.outsideCall().Answer(); got != answer || last.text != "Said: It holds." || last.root != (uuid.UUID{}) {
					t.Errorf("answered by %v, posted %+v; want %v and its text at the top", got, last, answer)
				}
				return
			}
			w.now = w.now.Add(24 * time.Hour)
			w.round()
			w.ended(run, workflows.RunFailed, workflows.ErrorStepFailed, invocations.OutcomeTimedOut)
		})
	}
}

// Two jobs that ask at once ask one question: the call the first opened is
// the step's, and the second's message goes.
func TestTwoJobsAskOneQuestion(t *testing.T) {
	w := newWorld(t)
	w.chat.join(w.channel, w.outside.agent)
	asking := w.chat.asking
	first := uuid.NewV7()
	w.chat.asking = func(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) error {
		w.chat.asking = asking
		other := in
		other.ID = first
		if err := asking(ctx, channelID, other); err != nil {
			t.Errorf("the other job: %v", err)
		}
		return asking(ctx, channelID, in)
	}
	started, err := w.runs.Start(w.as(w.member), w.outsideFlow("").ID, "it")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	if d := w.run(started.ID); d.State != workflows.RunWaiting || len(w.chat.posts) != 0 {
		t.Errorf("run %s %s, posts %+v; want it waiting without the second question", d.State, d.Error, w.chat.posts)
	}
	if call := w.outsideCall(); call.MessageID != first {
		t.Errorf("the call's question %v; want the first, %v", call.MessageID, first)
	}
}

// An owner who may no longer post where the step asked waits for nothing:
// the step fails as placeLost though its question stands.
func TestAnOwnerWhoMayNoLongerPostWaitsNoLonger(t *testing.T) {
	for name, lose := range map[string]func(*world){
		"the channel is archived":     func(w *world) { w.chat.archived[w.channel] = true },
		"they reply in threads alone": func(w *world) { w.chat.repliesOnly = true },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			run, _ := w.asksOutside("")
			w.chat.mu.Lock()
			lose(w)
			w.chat.mu.Unlock()
			w.now = w.now.Add(lookAgain)
			w.round()
			w.ended(run, workflows.RunFailed, workflows.ErrorPlaceLost, invocations.OutcomeStopped)
		})
	}
}

// Where the thread holds another question and the owner may post in
// threads alone, the step asks nothing at the top: it waits until the
// thread is free.
func TestAnOwnerWhoOnlyRepliesAsksNothingAtTheTop(t *testing.T) {
	w := newWorld(t)
	agent := w.outside.agent
	w.accounts.kinds[agent] = identity.KindService
	w.chat.join(w.channel, agent)
	wf := w.create(`{"trigger":{"kind":"command"},"steps":[{"id":"first","kind":"post","text":"starts"},
	  {"id":"fork","kind":"parallel","branches":[
	    {"steps":[{"id":"a","kind":"agent","agentId":"` + agent.String() + `","instruction":"Ask a"}]},
	    {"steps":[{"id":"b","kind":"agent","agentId":"` + agent.String() + `","instruction":"Ask b"}]}]}]}`)
	asking := w.chat.asking
	w.chat.asking = func(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) error {
		w.chat.repliesOnly = true // Post holds the lock
		return asking(ctx, channelID, in)
	}
	started, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	if d := w.run(started.ID); d.State != workflows.RunWaiting || len(w.chat.posts) != 2 {
		t.Fatalf("run %s %s, posts %+v; want the first question alone", d.State, d.Error, w.chat.posts)
	}
	thread := w.chat.posts[0].id
	w.agentPosts(thread, "for a")
	w.now = w.now.Add(askSoon)
	w.round()
	if len(w.chat.posts) != 4 || w.chat.posts[3].root != thread {
		t.Fatalf("posts %+v; want the second question in the thread", w.chat.posts)
	}
	w.agentPosts(thread, "for b")
	if d := w.run(started.ID); d.State != workflows.RunSucceeded {
		t.Errorf("run %s %s", d.State, d.Error)
	}
}
