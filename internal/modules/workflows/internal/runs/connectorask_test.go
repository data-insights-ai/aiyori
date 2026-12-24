// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// Only the yes of whoever the workflow acts for now counts: who took it
// over is asked with a message of their own, and the last owner's closes.
func TestANewOwnerIsAskedAnew(t *testing.T) {
	for name, early := range map[string]bool{"after the change": false, "answered before the run looked again": true} {
		w, wf, first := callAsks(t)
		w.chat.members[w.channel][w.other] = chat.RoleOwner
		if early && !w.chat.answer(first, w.owner, "a1", w.now) {
			t.Fatal("the owner could not answer")
		}
		for _, on := range []bool{false, true} {
			if _, err := w.defs.Update(w.as(w.other), wf.ID, workflows.Change{Version: wf.Version, Enabled: &on}); err != nil {
				t.Fatal(err)
			}
		}
		w.work()
		posts := w.chat.posted()
		if len(posts) != 2 || !w.chat.askOf(first).closed || len(w.tools.allowed) != 0 {
			t.Fatalf("%s: posts %+v, the first closed: %v, allowed %v", name, posts, w.chat.askOf(first).closed, w.tools.allowed)
		}
		if w.chat.answer(posts[1].id, w.owner, "a1", w.now) {
			t.Errorf("%s: the last owner answers the new question", name)
		}
		w.answers(posts[1].id, w.other, "a1")
		w.wantRun(wf, workflows.RunSucceeded)
		if len(w.tools.allowed) != 1 {
			t.Errorf("%s: allowed %v", name, w.tools.allowed)
		}
	}
}

// Every round of a repeat and every retry asks for its own call.
func TestEachRoundAndEachRetryAsksForItsCall(t *testing.T) {
	w := newWorld(t)
	w.tools.next = []connectors.CallQuestion{{Group: "mail", Guarded: true, Digest: "one"}}
	wf := w.create(fmt.Sprintf(`{"trigger":{"kind":"command","command":"nag"},"steps":[
	  {"id":"again","kind":"repeat","everyMinutes":30,"rounds":2,"do":[
	    {"id":"c","kind":"connector","connectorId":%q,"tool":"create"}]}]}`, ticketTool))
	id := w.startAs(wf)
	for round := 1; round <= 2; round++ {
		posts := w.chat.posted()
		if len(posts) != round {
			t.Fatalf("round %d: %d questions", round, len(posts))
		}
		w.answers(posts[round-1].id, w.owner, "a1")
		w.later(30 * time.Minute)
	}
	if d := w.run(id); d.State != workflows.RunSucceeded || len(w.tools.allowed) != 2 {
		t.Errorf("after two rounds: %s %s, allowed %v", d.State, d.Error, w.tools.allowed)
	}

	refused, flow, first := callAsks(t)
	refused.answers(first, refused.owner, "a2")
	failed := refused.onlyRun(flow)
	if _, err := refused.runs.Retry(refused.as(refused.owner), failed.ID); err != nil {
		t.Fatal(err)
	}
	refused.work()
	posts := refused.chat.posted()
	if len(posts) != 2 {
		t.Fatalf("after the retry: %+v", posts)
	}
	refused.answers(posts[1].id, refused.owner, "a1")
	refused.wantRun(flow, workflows.RunSucceeded)
}

// A call that reaches nobody new may still use the standing yes after an
// earlier attempt asked.
func TestAnAskedAttemptDoesNotSkipTheStandingYes(t *testing.T) {
	w := newWorld(t)
	w.tools.next = []connectors.CallQuestion{{Group: "connectors", Digest: "one"}}
	wf := w.create(toolFlow)
	w.typed(wf, "Printer")
	w.answers(w.chat.posted()[0].id, w.owner, "a2")
	w.tools.standing = true
	if _, err := w.runs.Retry(w.as(w.owner), w.onlyRun(wf).ID); err != nil {
		t.Fatal(err)
	}
	w.work()
	w.wantRun(wf, workflows.RunSucceeded)
	if len(w.chat.posted()) != 2 || len(w.tools.allowed) != 1 {
		t.Errorf("posts %+v, allowed %v", w.chat.posted(), w.tools.allowed)
	}
}

// The question says which account the call uses, and shows characters that
// hide or turn text around by their code point, as the assistants' card.
func TestTheQuestionHidesNothing(t *testing.T) {
	w := newWorld(t)
	w.tools.next = []connectors.CallQuestion{{
		Group: "mail", Guarded: true, Digest: "one", Account: "work@example.com", Recipients: []string{"eve\u200b@example.com"},
	}}
	w.typed(w.create(toolFlow), "invoice\u202Efdp.exe")
	text := w.chat.posted()[0].text
	for _, part := range []string{"`work@example.com`", "invoice⟨U+202E⟩fdp.exe", "eve⟨U+200B⟩@example.com"} {
		if !strings.Contains(text, part) {
			t.Errorf("the question misses %s: %s", part, text)
		}
	}
}

// Nothing goes out for a run that no longer waits: canceling it, a join
// that drops its branch and its time running out withdraw the call.
func TestACallNothingWaitsForIsWithdrawn(t *testing.T) {
	call := fmt.Sprintf(`{"id":"c","kind":"connector","connectorId":%q,"tool":"create"}`, ticketTool)
	ask := []connectors.CallQuestion{{Group: "mail", Guarded: true, Digest: "one"}}
	for name, c := range map[string]struct {
		flow string
		end  func(w *world, id uuid.UUID)
	}{
		"canceled": {flow: `{"trigger":{"kind":"command","command":"x"},"steps":[` + call + `]}`, end: func(w *world, id uuid.UUID) {
			if _, err := w.runs.Cancel(w.as(w.owner), id); err != nil {
				t.Fatal(err)
			}
		}},
		"timed out": {flow: `{"trigger":{"kind":"command","command":"x"},"steps":[` + call + `]}`, end: func(w *world, _ uuid.UUID) {
			w.later(31 * 24 * time.Hour)
		}},
		"a dropped branch": {flow: forkOf(`,"join":"any"`, call, `{"id":"p","kind":"post","text":"quick"}`), end: func(*world, uuid.UUID) {}},
	} {
		w := newWorld(t)
		w.tools.next = ask
		id := w.startAs(w.create(c.flow))
		c.end(w, id)
		if !w.tools.ended[w.call().ID] || len(w.tools.allowed) != 0 {
			t.Errorf("%s: ended %v, allowed %v", name, w.tools.ended, w.tools.allowed)
		}
		if first := w.chat.posted()[0]; !w.chat.askOf(first.id).closed {
			t.Errorf("%s: its question is still open", name)
		}
	}
}

// Once the run holds its answer a call keeps nothing; one whose answer the
// run could not hold keeps it for a retry.
func TestAnAnsweredCallIsEmptied(t *testing.T) {
	w := newWorld(t)
	w.tools.answer = `{"id":"T-7"}`
	wf := w.create(toolFlow)
	w.typed(wf, "Printer")
	if !w.tools.ended[w.call().ID] {
		t.Error("the call keeps its answer")
	}

	large := newWorld(t)
	large.tools.answer = `{"id":"` + strings.Repeat("x", 2000) + `"}`
	wf = large.create(toolFlow)
	large.policy(func(p *workflows.Policy) { p.Limits.DataPerRun = 1000 })
	large.typed(wf, "Printer")
	if r := large.onlyRun(wf); r.Error != workflows.ErrorDataLimit && r.State != workflows.RunFailed {
		t.Fatalf("the run: %s %s", r.State, r.Error)
	}
	if large.tools.ended[large.call().ID] {
		t.Error("the answer of a step to retry is gone")
	}
	large.policy(func(p *workflows.Policy) { p.Limits.DataPerRun = 100000 })
	if _, err := large.runs.Retry(large.as(large.owner), large.onlyRun(wf).ID); err != nil {
		t.Fatal(err)
	}
	large.work()
	large.wantRun(wf, workflows.RunSucceeded)
	if len(large.tools.order) != 1 {
		t.Errorf("%d calls", len(large.tools.order))
	}
}

// An input no message can show gets no yes: the step fails and says so.
func TestAnInputTooLongToShowFailsTheStep(t *testing.T) {
	w := newWorld(t)
	w.tools.next = []connectors.CallQuestion{{Group: "mail", Guarded: true, Digest: "one"}}
	wf := w.create(strings.Replace(toolFlow, "{{trigger.text}}", strings.Repeat("{{trigger.text}}", 10), 1))
	w.typed(wf, strings.Repeat("x", 4500))
	d := w.run(w.onlyRun(wf).ID)
	if len(w.chat.posted()) != 0 || d.State != workflows.RunFailed || d.Steps[0].Error != workflows.ErrorInputTooLong {
		t.Errorf("the run %s %s, its step %+v", d.State, d.Error, d.Steps[0])
	}
}

// Deleting a workflow ends its calls.
func TestADeletedWorkflowsCallsEnd(t *testing.T) {
	w, wf, _ := callAsks(t)
	if err := w.defs.Delete(w.as(w.owner), wf.ID); err != nil {
		t.Fatal(err)
	}
	if !w.tools.ended[w.call().ID] {
		t.Error("the call goes on")
	}
}

// A question whose job was lost before the run kept a word of it holds for
// what it showed: once the call asks something else, its yes lets nothing
// out, and the owner is asked anew.
func TestAYesToALostJobsQuestionIsNoYesToAnother(t *testing.T) {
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
	first := w.chat.posted()[0].id
	if !w.chat.answer(first, w.owner, "a1", w.now) {
		t.Fatal("the owner could not answer")
	}
	w.tools.calls[w.tools.order[0]].Digest = "two"
	if err := w.runs.Advance(t.Context(), started.ID); err != nil {
		t.Fatal(err)
	}
	posts := w.chat.posted()
	if len(posts) != 2 || len(w.tools.allowed) != 0 || !w.chat.askOf(first).closed {
		t.Fatalf("posts %+v, allowed %v", posts, w.tools.allowed)
	}
	w.answers(posts[1].id, w.owner, "a1")
	w.wantRun(wf, workflows.RunSucceeded)
	if !slices.Equal(w.tools.allowed, []string{"two"}) {
		t.Errorf("allowed %v", w.tools.allowed)
	}
}

// Who is asked A, then B, then A again gets a message they can answer each
// time: the first one closed without their answer. A job that knew only
// the older question closes the newer the same way.
func TestAQuestionAskedAgainCanBeAnswered(t *testing.T) {
	w, wf, first := callAsks(t)
	call := w.tools.calls[w.tools.order[0]]
	asks := func(digest string) uuid.UUID {
		t.Helper()
		call.Digest = digest
		w.later(time.Hour)
		posts := w.chat.posted()
		return posts[len(posts)-1].id
	}
	asks("two")
	again := asks("one")
	if len(w.chat.posted()) != 3 || !w.chat.askOf(first).closed || w.chat.askOf(again).closed {
		t.Fatalf("posts %+v", w.chat.posted())
	}
	w.answers(again, w.owner, "a1")
	w.wantRun(wf, workflows.RunSucceeded)
	if !slices.Equal(w.tools.allowed, []string{"one"}) {
		t.Errorf("allowed %v", w.tools.allowed)
	}
}

// A job lost right after it posted the question leaves nothing open once
// the run is canceled.
func TestALostJobsQuestionClosesWithItsRun(t *testing.T) {
	w := newWorld(t)
	w.tools.next = []connectors.CallQuestion{{Group: "mail", Guarded: true, Digest: "one"}}
	started, err := w.runs.Start(w.as(w.member), w.create(toolFlow).ID, "Printer")
	if err != nil {
		t.Fatal(err)
	}
	w.chat.posting = func() {
		if n, err := w.store.Questions(t.Context(), started.ID, w.call().ID); err != nil || len(n) != 1 {
			t.Errorf("the run knows of %v, %v before the question shows", n, err)
		}
	}
	if err := w.runs.Advance(t.Context(), started.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.runs.Cancel(w.as(w.owner), started.ID); err != nil {
		t.Fatal(err)
	}
	if !w.chat.askOf(w.chat.posted()[0].id).closed {
		t.Error("its question is still open")
	}
}
