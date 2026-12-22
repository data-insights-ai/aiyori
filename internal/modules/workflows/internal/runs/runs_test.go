// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// failingStep is a workflow whose step fails: it asks someone (other)
// outside its place.
const failingStep = `{"trigger":{"kind":"command","command":"y"},"steps":[{"id":"say","kind":"ask","people":["%s"],"question":"x","actions":["Yes"]}]}`

const commandPost = `{"trigger":{"kind":"command","command":"hello"},"steps":[
  {"id":"say","kind":"post","text":"{{trigger.person}} said: {{trigger.text}}"},
  {"id":"more","kind":"post","text":"and more"}]}`

// A person starts a command's run; it posts as the workflow's own
// account, which the owner added to the channel, in one thread of the
// run, and the run ends. A job that runs again posts nothing twice.
func TestACommandsRunPostsAsTheWorkflowsAccount(t *testing.T) {
	w := newWorld(t)
	wf := w.create(commandPost)
	started, err := w.runs.Start(w.as(w.member), wf.ID, "hi <@channel>")
	if err != nil || started.State != workflows.RunRunning {
		t.Fatalf("start: %+v %v", started, err)
	}
	w.work()
	if err := w.runs.Advance(context.Background(), started.ID); err != nil {
		t.Fatal(err)
	}
	posts := w.chat.posted()
	if len(posts) != 2 {
		t.Fatalf("posts %+v", posts)
	}
	account := posts[0].author
	if account == w.owner || account == w.member || w.accounts.kinds[account] != identity.KindService {
		t.Errorf("posted as %v, want the workflow's service account", account)
	}
	if want := "<@" + w.member.String() + "> said: hi"; !strings.HasPrefix(posts[0].text, want) || strings.Contains(posts[0].text, " <@channel>") {
		t.Errorf("text %q: the person as a mention, the input's mention escaped", posts[0].text)
	}
	if posts[1].root != posts[0].id || posts[1].author != account {
		t.Errorf("the second post goes to the run's thread: %+v", posts[1])
	}
	d := w.run(started.ID)
	if d.State != workflows.RunSucceeded || len(d.Steps) != 2 || d.Data["steps.say.message"] != posts[0].id.String() || d.StartedBy != w.member {
		t.Errorf("run %+v", d)
	}
	if w.audit.count(audit.WorkflowRunStarted) != 1 || w.audit.count(audit.WorkflowStepActed) != 2 {
		t.Errorf("audit %+v", w.audit.entries)
	}
	got, err := w.runs.Get(w.as(w.member), started.ID)
	if err != nil || got.Data != nil {
		t.Errorf("a member sees the run without its data: %+v %v", got, err)
	}
	// Deleting the workflow retires its account in a job: it leaves the
	// places it joined and is disabled, so nothing posts as it.
	err = w.defs.Delete(w.as(w.owner), wf.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	if !w.accounts.isDisabled(account) || w.chat.isMember(w.channel, account) {
		t.Errorf("after the delete: account disabled %v, still a member %v", w.accounts.isDisabled(account), w.chat.isMember(w.channel, account))
	}
}

// Who may not post in the workflow's channel starts no run, and a
// workflow whose trigger is no command is started by no one.
func TestOnlyAPosterStartsACommandsRun(t *testing.T) {
	w := newWorld(t)
	wf := w.create(commandPost)
	if _, err := w.runs.Start(w.as(w.other), wf.ID, ""); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("an outsider: %v", err)
	}
	member := w.create(`{"trigger":{"kind":"member"},"steps":[{"id":"a","kind":"wait","minutes":1}]}`)
	if _, err := w.runs.Start(w.as(w.member), member.ID, ""); !errors.Is(err, workflows.ErrConflict) {
		t.Errorf("a member trigger: %v", err)
	}
}

// Each step acts for the owner as they are at that moment: a step whose
// place the owner no longer reaches fails the run and pauses the
// workflow, and so does an owner who was disabled.
func TestAStepChecksTheOwnersRightsWhenItActs(t *testing.T) {
	w := newWorld(t)
	wf := w.create(`{"trigger":{"kind":"command","command":"x"},"steps":[
	  {"id":"elsewhere","kind":"post","place":"` + w.second.String() + `","text":"x"}]}`)
	started, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	w.chat.leave(w.second, w.owner)
	w.work()
	d := w.run(started.ID)
	if d.State != workflows.RunFailed || d.Error != workflows.ErrorPlaceLost || len(w.chat.posted()) != 0 {
		t.Errorf("run %+v, posts %+v", d, w.chat.posted())
	}
	paused, err := w.defs.Get(w.as(w.owner), wf.ID)
	if err != nil || paused.Enabled {
		t.Errorf("the workflow: %+v %v", paused, err)
	}

	w2 := newWorld(t)
	wf2 := w2.create(commandPost)
	started, err = w2.runs.Start(w2.as(w2.member), wf2.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	w2.accounts.disable(w2.owner)
	w2.work()
	if d := w2.run(started.ID); d.State != workflows.RunFailed || d.Error != workflows.ErrorOwnerLost {
		t.Errorf("a disabled owner: %+v", d)
	}
}

// A wait holds no job: the round wakes the run at its time, and a
// condition goes into the branch whose comparisons hold.
func TestAWaitEndsAtItsTimeAndAConditionBranches(t *testing.T) {
	w := newWorld(t)
	wf := w.create(`{"trigger":{"kind":"command","command":"x"},"steps":[
	  {"id":"later","kind":"wait","minutes":30},
	  {"id":"check","kind":"condition","comparisons":[{"value":"{{trigger.text}}","op":"contains","operand":"urgent"}],
	   "then":[{"id":"loud","kind":"post","text":"Urgent!"}],"otherwise":[{"id":"calm","kind":"post","text":"Later."}]}]}`)
	started, err := w.runs.Start(w.as(w.member), wf.ID, "This is URGENT")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	if d := w.run(started.ID); d.State != workflows.RunWaiting || !d.WaitUntil.Equal(w.now.Add(30*time.Minute)) {
		t.Fatalf("waiting: %+v", d)
	}
	w.now = w.now.Add(10 * time.Minute)
	if err := w.runs.Round(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ids := w.store.Enqueued(); len(ids) != 0 {
		t.Errorf("woken early: %v", ids)
	}
	w.now = w.now.Add(20 * time.Minute)
	if err := w.runs.Round(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.work()
	posts := w.chat.posted()
	if d := w.run(started.ID); d.State != workflows.RunSucceeded || len(posts) != 1 || posts[0].text != "Urgent!" {
		t.Errorf("run %+v, posts %+v", d, posts)
	}
}

// A person's message that matches starts one run, which reads the text
// as the owner when it uses it; an assistant's message, one that does not
// match and one where the owner does not read start none.
func TestAMessageStartsARunOnce(t *testing.T) {
	w := newWorld(t)
	w.create(`{"trigger":{"kind":"message","words":["help"]},"steps":[
	  {"id":"echo","kind":"post","thread":"trigger","text":"Got: {{trigger.text}}"}]}`)
	help := w.chat.message(w.channel, w.member, "I need help", identity.KindPerson)
	for range 2 {
		if err := w.runs.MessagePosted(context.Background(), w.channel, help); err != nil {
			t.Fatal(err)
		}
	}
	other := w.chat.message(w.channel, w.member, "all fine", identity.KindPerson)
	answer := w.chat.message(w.channel, w.bot, "help is here", identity.KindAssistant)
	for _, id := range []uuid.UUID{other, answer} {
		if err := w.runs.MessagePosted(context.Background(), w.channel, id); err != nil {
			t.Fatal(err)
		}
	}
	w.work()
	posts := w.chat.posted()
	if len(posts) != 1 || posts[0].root != help || posts[0].text != "Got: I need help" {
		t.Fatalf("posts %+v", posts)
	}
	// The workflow's own post fires nothing: it is no person's.
	if err := w.runs.MessagePosted(context.Background(), w.channel, posts[0].id); err != nil {
		t.Fatal(err)
	}
	w.work()
	if len(w.chat.posted()) != 1 {
		t.Errorf("the workflow answered itself")
	}
}

// A member trigger starts once per person, and only for a person.
func TestAMemberStartsARunOnce(t *testing.T) {
	w := newWorld(t)
	wf := w.create(`{"trigger":{"kind":"member"},"steps":[{"id":"hi","kind":"post","thread":"none","text":"Welcome {{trigger.member}}"}]}`)
	for _, id := range []uuid.UUID{w.other, w.other, w.bot} {
		if err := w.runs.MemberAdded(context.Background(), w.channel, id); err != nil {
			t.Fatal(err)
		}
	}
	w.work()
	list, _, err := w.runs.List(w.as(w.owner), wf.ID, uuid.UUID{}, 10)
	if err != nil || len(list) != 1 || list[0].Data["trigger.member"] != w.other.String() {
		t.Errorf("runs %+v %v", list, err)
	}
}

// A schedule fires at its times; the round only learns the first time,
// and a time that passed while the workflow was disabled fires nothing.
func TestAScheduleFiresAtItsTime(t *testing.T) {
	w := newWorld(t)
	wf := w.create(`{"trigger":{"kind":"schedule","everyMinutes":15},"steps":[{"id":"tick","kind":"post","thread":"none","text":"{{trigger.time}}"}]}`)
	round := func(after time.Duration) {
		w.now = w.now.Add(after)
		if err := w.runs.Round(context.Background()); err != nil {
			t.Fatal(err)
		}
		w.work()
	}
	round(0)
	if len(w.chat.posted()) != 0 {
		t.Fatal("fired before its time")
	}
	round(15 * time.Minute)
	round(time.Minute)
	if posts := w.chat.posted(); len(posts) != 1 || posts[0].text != "2026-12-15T09:15:00Z" {
		t.Errorf("posts %+v", posts)
	}
	off, err := w.defs.Update(w.as(w.owner), wf.ID, workflows.Change{Version: 1, Enabled: new(false)})
	if err != nil {
		t.Fatal(err)
	}
	round(time.Hour)
	if _, err := w.defs.Update(w.as(w.owner), wf.ID, workflows.Change{Version: off.Version, Enabled: new(true)}); err != nil {
		t.Fatal(err)
	}
	round(0)
	if n := len(w.chat.posted()); n != 1 {
		t.Errorf("a time missed while disabled fired: %d posts", n)
	}
}

// A manager cancels a run that has not ended and lets a failed one go on;
// a member does neither.
func TestAManagerCancelsAndRetriesARun(t *testing.T) {
	w := newWorld(t)
	wf := w.create(`{"trigger":{"kind":"command","command":"x"},"steps":[{"id":"later","kind":"wait","minutes":30}]}`)
	started, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	if _, err := w.runs.Cancel(w.as(w.member), started.ID); !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("a member cancels: %v", err)
	}
	canceled, err := w.runs.Cancel(w.as(w.owner), started.ID)
	if err != nil || canceled.State != workflows.RunCanceled {
		t.Fatalf("cancel: %+v %v", canceled, err)
	}
	if _, err := w.runs.Cancel(w.as(w.owner), started.ID); !errors.Is(err, workflows.ErrConflict) {
		t.Errorf("cancel an ended run: %v", err)
	}
	w2 := newWorld(t)
	wf2 := w2.create(fmt.Sprintf(failingStep, w2.other))
	run2, err := w2.runs.Start(w2.as(w2.member), wf2.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	w2.work()
	failed := w2.run(run2.ID)
	if failed.State != workflows.RunFailed || failed.Error != workflows.ErrorStepFailed || failed.Steps[0].Error != workflows.ErrorStepFailed {
		t.Fatalf("a step that failed: %+v", failed)
	}
	if _, err := w2.runs.Retry(w2.as(w2.member), run2.ID); !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("a member retries: %v", err)
	}
	again, err := w2.runs.Retry(w2.as(w2.owner), run2.ID)
	if err != nil || again.State != workflows.RunRunning {
		t.Errorf("retry: %+v %v", again, err)
	}
}

// Failed runs in a row pause the workflow.
func TestFailedRunsInARowPauseTheWorkflow(t *testing.T) {
	w := newWorld(t)
	wf := w.create(fmt.Sprintf(failingStep, w.other))
	for i := range workflows.DefaultLimits.FailuresBeforePause {
		if _, err := w.runs.Start(w.as(w.member), wf.ID, ""); err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
		w.now = w.now.Add(time.Second)
		w.work()
	}
	got, err := w.defs.Get(w.as(w.owner), wf.ID)
	if err != nil || got.Enabled {
		t.Errorf("after %d failed runs: %+v %v", workflows.DefaultLimits.FailuresBeforePause, got, err)
	}
}

// A key limited to channels starts no run of a workflow that acts
// beyond them.
func TestAKeyLimitedToChannelsStartsOnlyWorkflowsWithinThem(t *testing.T) {
	w := newWorld(t)
	wf := w.create(`{"trigger":{"kind":"command","command":"x"},"steps":[{"id":"say","kind":"post","place":"` + w.second.String() + `","text":"x"}]}`)
	limited := identity.WithPrincipal(context.Background(), identity.Principal{
		UserID: w.owner, Role: identity.RoleMember, KeyID: uuid.NewV7(), Channels: []uuid.UUID{w.channel},
	})
	if _, err := w.runs.Start(limited, wf.ID, ""); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("a workflow beyond the key's channels: %v", err)
	}
}

// An event the relay delivers after its person was disabled or erased
// starts no run: no run keeps the id of a person no longer active.
func TestAnEventOfAPersonNoLongerActiveStartsNoRun(t *testing.T) {
	for name, c := range map[string]struct {
		def  string
		fire func(w *world) error
	}{
		"a message": {`{"trigger":{"kind":"message","words":["help"]},"steps":[{"id":"echo","kind":"post","thread":"trigger","text":"{{trigger.text}}"}]}`,
			func(w *world) error {
				return w.runs.MessagePosted(context.Background(), w.channel, w.chat.message(w.channel, w.member, "I need help", identity.KindPerson))
			}},
		"a member": {`{"trigger":{"kind":"member"},"steps":[{"id":"hi","kind":"post","thread":"none","text":"Welcome {{trigger.member}}"}]}`,
			func(w *world) error { return w.runs.MemberAdded(context.Background(), w.channel, w.member) }},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			wf := w.create(c.def)
			w.accounts.disable(w.member)
			if err := c.fire(w); err != nil {
				t.Fatal(err)
			}
			w.work()
			list, _, err := w.runs.List(w.as(w.owner), wf.ID, uuid.UUID{}, 10)
			if err != nil || len(list) != 0 {
				t.Errorf("runs %+v %v", list, err)
			}
		})
	}
}

// A workflow enabled again after failures pauses only after
// FailuresBeforePause new failures, not on its first.
func TestAWorkflowEnabledAgainCountsItsFailuresAnew(t *testing.T) {
	w := newWorld(t)
	wf := w.create(fmt.Sprintf(failingStep, w.other))
	for range workflows.DefaultLimits.FailuresBeforePause {
		w.runOnce(wf.ID)
	}
	if err := w.setEnabled(wf.ID, true); err != nil {
		t.Fatal(err)
	}
	for i := range workflows.DefaultLimits.FailuresBeforePause {
		w.now = w.now.Add(time.Second)
		w.runOnce(wf.ID)
		got, err := w.defs.Get(w.as(w.owner), wf.ID)
		if paused := err == nil && !got.Enabled; paused != (i == workflows.DefaultLimits.FailuresBeforePause-1) {
			t.Fatalf("after %d new failures: enabled %v, %v", i+1, got.Enabled, err)
		}
	}
}

// A post beside the trigger's message answers where that message is: at
// the top for one at the top, in its thread for a reply, as an outgoing
// webhook answered.
func TestAPostBesideTheTriggerAnswersWhereItIs(t *testing.T) {
	w := newWorld(t)
	w.create(`{"trigger":{"kind":"message","words":["help"]},"steps":[
	  {"id":"echo","kind":"post","thread":"beside","text":"Got it"}]}`)
	top := w.chat.message(w.channel, w.member, "help", identity.KindPerson)
	reply := w.chat.message(w.channel, w.member, "help again", identity.KindPerson)
	w.chat.mu.Lock()
	m := w.chat.messages[reply]
	m.ThreadRootID = top
	w.chat.messages[reply] = m
	w.chat.mu.Unlock()
	for _, id := range []uuid.UUID{top, reply} {
		if err := w.runs.MessagePosted(context.Background(), w.channel, id); err != nil {
			t.Fatal(err)
		}
		w.work()
	}
	posts := w.chat.posted()
	if len(posts) != 2 || posts[0].root != (uuid.UUID{}) || posts[1].root != top {
		t.Errorf("posts %+v", posts)
	}
}
