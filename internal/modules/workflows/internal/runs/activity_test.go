// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

const quietly = `{"trigger":{"kind":"quiet","quietMinutes":10,"minMessages":3,"maxWaitMinutes":30},"steps":[
  {"id":"p","kind":"post","text":"quiet from {{trigger.first}} to {{trigger.message}}"}]}`

// say posts a message at the world's time, and has the triggers hear it.
func (w *world) say(author uuid.UUID, kind identity.Kind) uuid.UUID {
	w.t.Helper()
	id := w.chat.message(w.channel, author, "hello", kind)
	w.chat.mu.Lock()
	m := w.chat.messages[id]
	m.CreatedAt = w.now
	w.chat.messages[id] = m
	w.chat.mu.Unlock()
	// Twice, as the relay may deliver it.
	for range 2 {
		if err := w.runs.MessagePosted(context.Background(), w.channel, id); err != nil {
			w.t.Fatal(err)
		}
	}
	return id
}

// The trigger fires once its place was quiet after enough messages of
// people, then counts anew.
func TestAQuietPlaceStartsARun(t *testing.T) {
	w := newWorld(t)
	w.create(quietly)
	first := w.say(w.member, identity.KindPerson)
	w.say(w.owner, identity.KindPerson)
	w.say(w.bot, identity.KindAssistant)
	w.later(11 * time.Minute)
	if len(w.texts()) != 0 {
		t.Fatalf("two messages of people fired: %v", w.texts())
	}
	last := w.say(w.member, identity.KindPerson)
	w.later(9 * time.Minute)
	if len(w.texts()) != 0 {
		t.Fatalf("fired before it was quiet: %v", w.texts())
	}
	w.later(time.Minute)
	if want := "quiet from " + first.String() + " to " + last.String(); len(w.texts()) != 1 || w.lastText() != want {
		t.Fatalf("posted %v; want %q", w.texts(), want)
	}
	w.later(time.Hour)
	if len(w.texts()) != 1 {
		t.Errorf("fired again for the same messages: %v", w.texts())
	}
}

// A place that is never quiet fires at the latest maxWaitMinutes after
// the first message.
func TestABusyPlaceStartsARunAtTheLongestWait(t *testing.T) {
	w := newWorld(t)
	w.create(quietly)
	for range 6 {
		w.say(w.member, identity.KindPerson)
		w.later(5 * time.Minute)
	}
	if len(w.texts()) != 1 {
		t.Errorf("posted %v; want one run after 30 minutes", w.texts())
	}
}

// What was said while the workflow was off does not count.
func TestMessagesBeforeAnEnablingDoNotCount(t *testing.T) {
	w := newWorld(t)
	wf := w.create(quietly)
	for range 3 {
		w.say(w.member, identity.KindPerson)
	}
	for _, on := range []bool{false, true} {
		w.now = w.now.Add(time.Minute)
		changed, err := w.defs.Update(w.as(w.owner), wf.ID, workflows.Change{Version: wf.Version, Enabled: &on})
		if err != nil {
			t.Fatal(err)
		}
		wf = changed
	}
	w.say(w.member, identity.KindPerson)
	w.later(time.Hour)
	if len(w.texts()) != 0 {
		t.Errorf("posted %v", w.texts())
	}
}

const request = `{"trigger":{"kind":"form","text":"Ask for a day off","buttons":["Send"],"questions":{"when":"When?","why":"Why?"}},"steps":[
  {"id":"p","kind":"post","text":"{{trigger.action}}: {{trigger.values.when}}, {{trigger.values.why}}","buttons":["Approve"]}]}`

// press answers a message as a person and has the runs hear it, twice as
// the relay may.
func (w *world) press(message, person uuid.UUID, values map[string]rich.FieldValue) {
	w.t.Helper()
	if !w.chat.answer(message, person, "a1", w.now) {
		w.t.Fatal("chat did not take the answer")
	}
	w.chat.mu.Lock()
	answers := w.chat.asks[message].answers
	answers[len(answers)-1].Values = values
	w.chat.mu.Unlock()
	for range 2 {
		if err := w.runs.FormAnswered(context.Background(), message, person); err != nil {
			w.t.Fatal(err)
		}
	}
	w.work()
}

// The round posts one form, whose answers each start a run with what was
// typed; a press of what that run posted starts one a level deeper.
func TestAStandingFormStartsARunPerAnswer(t *testing.T) {
	w := newWorld(t)
	wf := w.create(request)
	w.later(time.Minute)
	w.later(time.Minute)
	posts := w.chat.posted()
	if len(posts) != 1 || !strings.HasPrefix(posts[0].text, "Ask for a day off\n") || !strings.Contains(posts[0].text, "verwaltet") {
		t.Fatalf("the form: %+v", posts)
	}
	form := posts[0].id
	if ui := w.chat.askOf(form).ui; !ui.PerPerson || len(ui.UI.Components) != 5 {
		t.Errorf("the form's fields: %+v", ui)
	}
	w.press(form, w.member, map[string]rich.FieldValue{"when": {Text: "Friday"}, "why": {Text: "Trip"}})
	w.press(form, w.owner, map[string]rich.FieldValue{"when": {Text: "Monday"}, "why": {Text: "Rest"}})
	if all := w.texts(); len(all) != 3 || all[1] != "Send: Friday, Trip" || all[2] != "Send: Monday, Rest" {
		t.Fatalf("posted %v", all)
	}
	w.press(w.chat.posted()[1].id, w.owner, nil)
	depths := map[int]int{}
	for _, r := range w.runsOf(wf) {
		depths[r.Depth]++
	}
	if depths[0] != 2 || depths[1] != 1 {
		t.Errorf("runs by depth: %v", depths)
	}
}

// A form whose message retention removed is posted anew in the same round,
// and a round asks chat once about all that stand.
func TestAFormRetentionRemovedIsPostedAnew(t *testing.T) {
	w := newWorld(t)
	wf := w.create(request)
	w.create(request)
	w.later(time.Minute)
	w.chat.deletions = 0
	w.later(time.Minute)
	posts := w.chat.posted()
	if len(posts) != 2 || w.chat.deletions != 1 {
		t.Fatalf("%d forms, asked chat %d times", len(posts), w.chat.deletions)
	}
	w.chat.remove(posts[0].id, false)
	w.later(time.Minute)
	w.later(time.Minute)
	posts = w.chat.posted()
	if len(posts) != 3 {
		t.Fatalf("posted %v", w.texts())
	}
	got, err := w.defs.Get(w.as(w.owner), wf.ID)
	if err != nil || !got.Enabled {
		t.Errorf("the workflow: enabled %v, %v", got.Enabled, err)
	}
	w.press(posts[2].id, w.member, map[string]rich.FieldValue{"when": {Text: "Friday"}, "why": {Text: "Trip"}})
	if all := w.texts(); len(all) != 4 {
		t.Errorf("an answer to the new form: posted %v", all)
	}
}

// A form a person deleted is not posted again behind their back: its
// workflow pauses and says why, until someone enables it again.
func TestAFormAPersonDeletedPausesItsWorkflow(t *testing.T) {
	w := newWorld(t)
	wf := w.create(request)
	w.later(time.Minute)
	w.chat.remove(w.chat.posted()[0].id, true)
	w.later(time.Minute)
	w.later(time.Minute)
	got, err := w.defs.Get(w.as(w.owner), wf.ID)
	if err != nil || got.Enabled || got.PausedReason != workflows.ErrorFormDeleted || len(w.chat.posted()) != 1 {
		t.Fatalf("enabled %v, paused for %q (%v), posted %v", got.Enabled, got.PausedReason, err, w.texts())
	}
	on := true
	if _, err := w.defs.Update(w.as(w.owner), wf.ID, workflows.Change{Version: got.Version, Enabled: &on}); err != nil {
		t.Fatal(err)
	}
	w.later(time.Minute)
	if len(w.chat.posted()) != 2 {
		t.Errorf("once enabled again: posted %v", w.texts())
	}
}

// A new version, a pause and a deletion close the form that stood.
func TestAFormClosesWithItsVersionAndWorkflow(t *testing.T) {
	w := newWorld(t)
	wf := w.create(request)
	w.later(time.Minute)
	changed, err := w.defs.Update(w.as(w.owner), wf.ID, workflows.Change{
		Version: wf.Version, Definition: []byte(`{"trigger":{"kind":"form","text":"New form","buttons":["Send"]},"steps":[{"id":"p","kind":"post","text":"x"}]}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	w.later(time.Minute)
	posts := w.chat.posted()
	if len(posts) != 2 || !w.chat.askOf(posts[0].id).closed || w.chat.askOf(posts[1].id).closed {
		t.Fatalf("after the new version: %+v", posts)
	}
	if err := w.defs.Delete(w.as(w.owner), changed.ID); err != nil {
		t.Fatal(err)
	}
	w.work()
	if !w.chat.askOf(posts[1].id).closed {
		t.Error("the deleted workflow's form is still open")
	}
	w.later(time.Minute)
	if len(w.chat.posted()) != 2 {
		t.Errorf("posted %v", w.texts())
	}
}

// A workspace workflow's quiet trigger fires only where its label still is.
func TestAQuietPlaceWithoutTheLabelStartsNothing(t *testing.T) {
	for _, off := range []bool{false, true} {
		w := newWorld(t)
		w.workspace(quietly)
		for range 3 {
			w.say(w.member, identity.KindPerson)
		}
		if off {
			w.labels.takeOff(w.channel, w.customer)
		}
		w.later(time.Hour)
		if want := map[bool]int{false: 1, true: 0}[off]; len(w.texts()) != want {
			t.Errorf("label off %v: posted %v; want %d", off, w.texts(), want)
		}
	}
}

// A poll an assistant made answering a workflow's run starts a run below
// it, so two that answer each other end at the depth limit.
func TestAnAssistantsPollOfARunStartsOneBelowIt(t *testing.T) {
	w := newWorld(t)
	wf := w.create(`{"trigger":{"kind":"poll"},"steps":[{"id":"p","kind":"post","text":"closed"}]}`)
	asked := w.startAs(w.create(pollThen))
	poll := w.chat.posted()[0].id
	made := uuid.NewV7()
	w.chat.mu.Lock()
	m := w.chat.messages[poll]
	m.ID, m.Answer = made, chat.Answer{WorkflowRun: asked}
	w.chat.messages[made], w.chat.polls[made] = m, w.chat.polls[poll]
	w.chat.mu.Unlock()
	w.chat.closedByPerson(made)
	w.pollClosed(made)
	if started := w.runsOf(wf); len(started) != 1 || started[0].Depth != 1 {
		t.Errorf("started %+v; want one at depth 1", started)
	}
}

// A closed poll of the place starts a run with its result, once.
func TestAClosedPollStartsARun(t *testing.T) {
	w := newWorld(t)
	w.create(`{"trigger":{"kind":"poll"},"steps":[{"id":"p","kind":"post","text":"{{trigger.winner}} with {{trigger.voters}}, tie {{trigger.tie}}"}]}`)
	id := w.startAs(w.create(pollThen))
	poll := w.chat.posted()[0].id
	w.chat.vote(poll, 1)
	w.chat.closedByPerson(poll)
	w.pollClosed(poll)
	w.pollClosed(poll)
	w.work()
	if d := w.run(id); d.State != workflows.RunSucceeded {
		t.Errorf("the poll step's run: %s %s", d.State, d.Error)
	}
	fired := 0
	for _, text := range w.texts() {
		if text == "Pizza with 1, tie false" {
			fired++
		}
	}
	if fired != 1 {
		t.Errorf("posted %v", w.texts())
	}
}
