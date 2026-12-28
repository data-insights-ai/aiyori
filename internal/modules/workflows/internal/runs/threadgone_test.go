// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// staysOn checks that the workflow is on and its account still in the
// channel: what a member deletes pauses nobody's workflow.
func (w *world) staysOn(wf workflows.Workflow) {
	w.t.Helper()
	got, err := w.defs.Get(w.as(w.owner), wf.ID)
	if err != nil || !got.Enabled || !w.chat.isMember(w.channel, got.AccountID) {
		w.t.Errorf("enabled %t, its account a member %t, %v; want both", got.Enabled, w.chat.isMember(w.channel, got.AccountID), err)
	}
}

// asksInThread has a member's message start a workflow that asks the agent
// in the message's thread, and returns it, its run and both messages.
func (w *world) asksInThread() (workflows.Workflow, uuid.UUID, uuid.UUID, post) {
	w.t.Helper()
	w.accounts.kinds[w.outside.agent] = identity.KindService
	w.chat.join(w.channel, w.outside.agent)
	wf := w.create(`{"trigger":{"kind":"message","words":["hello"]},"steps":[
	  {"id":"a","kind":"agent","agentId":"` + w.outside.agent.String() + `","instruction":"Check it","thread":"trigger"},
	  {"id":"say","kind":"post","thread":"trigger","text":"Said: {{steps.a.text}}"}]}`)
	trigger := w.say(w.member, identity.KindPerson)
	w.work()
	run := w.onlyRun(wf).ID
	if d := w.run(run); d.State != workflows.RunWaiting || len(w.chat.posts) != 1 || w.chat.posts[0].root != trigger {
		w.t.Fatalf("run %s %s, posts %+v; want its question in the thread", d.State, d.Error, w.chat.posts)
	}
	return wf, run, trigger, w.chat.posts[0]
}

// A step waits on for its agent when the thread it asked in is gone: a
// member who deletes the message that started the workflow ends neither
// the step nor the workflow, also where the owner may only reply.
func TestAStepOutlivesItsThread(t *testing.T) {
	for name, gone := range map[string]func(w *world, trigger, question uuid.UUID){
		"the trigger's message is deleted": func(w *world, trigger, _ uuid.UUID) { w.chat.remove(trigger, true) },
		"the thread is removed": func(w *world, trigger, question uuid.UUID) {
			w.chat.remove(trigger, false)
			w.chat.remove(question, false)
		},
	} {
		for _, answered := range []bool{true, false} {
			t.Run(name+map[bool]string{true: ", answered", false: ", never answered"}[answered], func(t *testing.T) {
				w := newWorld(t)
				wf, run, trigger, question := w.asksInThread()
				gone(w, trigger, question.id)
				w.chat.repliesOnly = true
				w.later(lookAgain)
				w.chat.repliesOnly = false
				if d := w.run(run); d.State != workflows.RunWaiting {
					t.Fatalf("run %s %s; want it waiting", d.State, d.Error)
				}
				w.staysOn(wf)
				if !answered {
					w.later(24 * time.Hour)
					w.ended(run, workflows.RunFailed, workflows.ErrorStepFailed, invocations.OutcomeTimedOut)
					w.staysOn(wf)
					return
				}
				w.agentNames(w.outsideCall(), "It holds.")
				w.ended(run, workflows.RunSucceeded, "", invocations.OutcomeAnswered)
				if last := w.chat.posts[len(w.chat.posts)-1]; last.text != "Said: It holds." || last.root != (uuid.UUID{}) {
					t.Errorf("posted %+v; want the answer's text at the top", last)
				}
				w.staysOn(wf)
			})
		}
	}
}

// An answer that is there counts, whatever became of the thread before the
// step read it.
func TestAnAnswerCountsThoughItsThreadIsGone(t *testing.T) {
	w := newWorld(t)
	_, run, trigger, _ := w.asksInThread()
	m, err := w.chat.Post(w.as(w.outside.agent), w.channel, chat.NewMessage{ID: uuid.NewV7(), ThreadRootID: trigger, Markdown: "It holds."})
	if err != nil {
		t.Fatal(err)
	}
	w.chat.remove(trigger, true)
	w.hears(trigger, m.ID)
	w.ended(run, workflows.RunSucceeded, "", invocations.OutcomeAnswered)
	if last := w.chat.posts[len(w.chat.posts)-1]; last.text != "Said: It holds." {
		t.Errorf("posted %+v; want the answer's text", last)
	}
}

// A post whose thread lost its first message starts the run's next thread.
func TestAPostWhoseThreadIsGoneStartsAnother(t *testing.T) {
	for name, byPerson := range map[string]bool{"deleted": true, "removed": false} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			wf := w.create(`{"trigger":{"kind":"command"},"steps":[{"id":"one","kind":"post","text":"one"},
			  {"id":"rest","kind":"wait","minutes":5},{"id":"two","kind":"post","text":"two"},{"id":"three","kind":"post","text":"three"}]}`)
			started, err := w.runs.Start(w.as(w.member), wf.ID, "")
			if err != nil {
				t.Fatal(err)
			}
			w.work()
			w.chat.remove(w.chat.posts[0].id, byPerson)
			w.later(5 * time.Minute)
			if d := w.run(started.ID); d.State != workflows.RunSucceeded || len(w.chat.posts) != 3 {
				t.Fatalf("run %s %s, posts %+v", d.State, d.Error, w.chat.posts)
			}
			if two, three := w.chat.posts[1], w.chat.posts[2]; two.root != (uuid.UUID{}) || three.root != two.id {
				t.Errorf("posted %+v and %+v; want the second in the thread of the first", two, three)
			}
			w.staysOn(wf)
		})
	}
}

// A trigger's message that is a reply leaves its thread there when it is
// deleted: the post still goes into it.
func TestAPostKeepsTheThreadOfADeletedReply(t *testing.T) {
	for _, mode := range []string{"trigger", "beside"} {
		t.Run(mode, func(t *testing.T) {
			w := newWorld(t)
			wf := w.create(`{"trigger":{"kind":"message","words":["help"]},"steps":[{"id":"rest","kind":"wait","minutes":5},
			  {"id":"echo","kind":"post","thread":"` + mode + `","text":"Got it"}]}`)
			top := w.chat.message(w.channel, w.member, "a question", identity.KindPerson)
			reply := w.reply(top, "help")
			if err := w.runs.MessagePosted(context.Background(), w.channel, reply); err != nil {
				t.Fatal(err)
			}
			w.work()
			w.chat.remove(reply, true)
			w.later(5 * time.Minute)
			if d := w.onlyRun(wf); d.State != workflows.RunSucceeded || len(w.chat.posts) != 1 || w.chat.posts[0].root != top {
				t.Errorf("run %s %s, posts %+v; want one in the reply's thread", d.State, d.Error, w.chat.posts)
			}
		})
	}
}

// Where the owner may only reply and the thread is gone, the step has
// nowhere to post: it fails, and the workflow stays on, as the owner lost
// nothing.
func TestAReplyWithoutItsThreadFailsTheStepAlone(t *testing.T) {
	w := newWorld(t)
	wf := w.create(`{"trigger":{"kind":"message","words":["hello"]},"steps":[{"id":"rest","kind":"wait","minutes":5},
	  {"id":"echo","kind":"post","thread":"trigger","text":"Got it"}]}`)
	trigger := w.say(w.member, identity.KindPerson)
	w.work()
	run := w.onlyRun(wf).ID
	w.chat.remove(trigger, true)
	w.chat.repliesOnly = true
	w.later(5 * time.Minute)
	if d := w.run(run); d.State != workflows.RunFailed || d.Error != workflows.ErrorStepFailed || len(w.chat.posts) != 0 {
		t.Errorf("run %s %s, posts %+v; want stepFailed", d.State, d.Error, w.chat.posts)
	}
	got, err := w.defs.Get(w.as(w.owner), wf.ID)
	if err != nil || !got.Enabled {
		t.Errorf("enabled %t, %v", got.Enabled, err)
	}
}
