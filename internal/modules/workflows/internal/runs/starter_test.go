// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

const (
	aloneCommand = `{"trigger":{"kind":"command","command":"who"},"steps":[
  {"id":"tell","kind":"tell","text":"On call: Ann. {{trigger.text}}"}]}`
	aloneForm = `{"trigger":{"kind":"form","text":"Ask","buttons":["Send"]},"steps":[{"id":"tell","kind":"tell","text":"Got it"}]}`
)

// OpenDirect implements runs.Chat: the conversation of exactly the caller
// and others, made the first time.
func (c *fakeChat) OpenDirect(ctx context.Context, others []uuid.UUID) (chat.ChannelView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	people, _ := chat.DirectKey(append([]uuid.UUID{c.caller(ctx)}, others...))
	for id, kind := range c.kinds {
		in := kind == chat.KindDirect && len(c.members[id]) == len(people)
		for _, p := range people {
			in = in && c.members[id][p] != ""
		}
		if in {
			return chat.ChannelView{ID: id, Kind: kind, Role: chat.RoleMember}, nil
		}
	}
	id := uuid.NewV7()
	c.members[id] = map[uuid.UUID]chat.Role{}
	for _, p := range people {
		c.members[id][p] = chat.RoleMember
	}
	if c.kinds == nil {
		c.kinds = map[uuid.UUID]chat.Kind{}
	}
	c.kinds[id] = chat.KindDirect
	return chat.ChannelView{ID: id, Kind: chat.KindDirect, Role: chat.RoleMember}, nil
}

// asked runs /who as person and returns the run's id.
func (w *world) asked(person uuid.UUID) uuid.UUID {
	w.t.Helper()
	r, ok, err := w.runs.Commands().Run(w.as(person), w.at(person, w.channel), module.SlashRun{Name: "who", Arguments: "Thanks"})
	if err != nil || !ok {
		w.t.Fatalf("run: %v %v", ok, err)
	}
	return r.WorkflowRunID
}

// The person who typed the command alone gets the post, from the
// workflow's own account, in one conversation however often they ask;
// the channel sees nothing.
func TestAPostForThePersonWhoStartedTheRun(t *testing.T) {
	w := newWorld(t)
	wf := w.create(aloneCommand)
	first := w.asked(w.member)
	w.work()
	w.asked(w.member)
	w.work()
	posts := w.chat.posted()
	if len(posts) != 2 || posts[0].channel != posts[1].channel || posts[0].text != "On call: Ann. Thanks" {
		t.Fatalf("posts %+v", posts)
	}
	stored, err := w.store.Workflow(t.Context(), wf.ID)
	if err != nil {
		t.Fatal(err)
	}
	p := posts[0]
	if p.author != stored.AccountID || p.run.ID != first || !w.chat.isMember(p.channel, w.member) || w.chat.isMember(p.channel, w.owner) {
		t.Errorf("post %+v by %v", p, stored.AccountID)
	}
	if d := w.run(first); d.State != workflows.RunSucceeded || d.Data["steps.tell.message"] != "" {
		t.Errorf("run %+v", d.Run)
	}
}

// A job lost after it posted posts nothing again.
func TestAPostForTheStarterComesOnce(t *testing.T) {
	w := newWorld(t)
	w.create(aloneCommand)
	id := w.asked(w.member)
	w.onStore(&movesLost{Store: w.store, fails: 1})
	if err := w.runs.Advance(context.Background(), id); err == nil {
		t.Fatal("the lost move did not fail")
	}
	if err := w.runs.Advance(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if posts := w.chat.posted(); len(posts) != 1 || w.run(id).State != workflows.RunSucceeded {
		t.Errorf("posts %+v, run %+v", posts, w.run(id).Run)
	}
}

// Who answered the form gets the post, not the workflow's owner.
func TestAPostForWhoAnsweredTheForm(t *testing.T) {
	w := newWorld(t)
	wf := w.create(aloneForm)
	r, err := w.runs.Begin(t.Context(), wf, workflows.Started{
		Trigger: "form", TriggerKey: "form:1", Data: map[string]string{"trigger.person": w.member.String(), "trigger.place": w.channel.String()},
	})
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	posts := w.chat.posted()
	if len(posts) != 1 || !w.chat.isMember(posts[0].channel, w.member) || w.chat.isMember(posts[0].channel, w.owner) {
		t.Errorf("posts %+v, run %+v", posts, w.run(r.ID).Run)
	}
}

// Nobody is written to when no person started the run, or that person no
// longer reads the channel: the step fails.
func TestNoPostForAStarterWhoIsNone(t *testing.T) {
	for name, prepare := range map[string]func(*world) workflows.Started{
		"another workflow": func(w *world) workflows.Started {
			return workflows.Started{Data: map[string]string{"trigger.person": w.owner.String()}}
		},
		"an assistant": func(w *world) workflows.Started { return workflows.Started{StartedBy: w.bot} },
		"who left": func(w *world) workflows.Started {
			delete(w.chat.members[w.channel], w.member)
			return workflows.Started{StartedBy: w.member}
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			wf := w.create(aloneCommand)
			st := prepare(w)
			st.Trigger, st.TriggerKey = "command", "command:1"
			r, err := w.runs.Begin(t.Context(), wf, st)
			if err != nil {
				t.Fatal(err)
			}
			w.work()
			if d := w.run(r.ID); d.State != workflows.RunFailed || len(w.chat.posted()) != 0 {
				t.Errorf("run %+v, posts %+v", d.Run, w.chat.posted())
			}
		})
	}
}

// A person's own workflow writes to them as they are, in their notes to
// themselves, marked as the workflow's, and needs no place for it.
func TestAPersonsWorkflowWritesToThemselves(t *testing.T) {
	w := newWorld(t)
	wf, err := w.defs.Create(w.as(w.owner), workflows.Request{Scope: workflows.ScopePerson, Name: "Mine", Definition: []byte(
		`{"trigger":{"kind":"command","label":"Go"},"steps":[{"id":"tell","kind":"tell","text":"Hi"}]}`)})
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.runs.Begin(t.Context(), wf, workflows.Started{Trigger: "command", TriggerKey: "command:1", StartedBy: w.owner})
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	posts := w.chat.posted()
	if len(posts) != 1 || posts[0].author != w.owner || posts[0].automation == nil || len(w.chat.members[posts[0].channel]) != 1 {
		t.Errorf("posts %+v", posts)
	}
}

// The form of a person's own workflow has no channel of the run: who
// answered it is written to while they read the form's place.
func TestAPersonsFormTellsWhoStillReadsItsPlace(t *testing.T) {
	for name, leaves := range map[string]bool{"a member": false, "who left": true} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			wf, err := w.defs.Create(w.as(w.owner), workflows.Request{Scope: workflows.ScopePerson, Name: "Mine", Definition: []byte(
				`{"trigger":{"kind":"form","place":"` + w.channel.String() + `","text":"Ask","buttons":["Send"]},"steps":[{"id":"tell","kind":"tell","text":"Got it"}]}`)})
			if err != nil {
				t.Fatal(err)
			}
			if leaves {
				delete(w.chat.members[w.channel], w.member)
			}
			r, err := w.runs.Begin(t.Context(), wf, workflows.Started{
				Trigger: "form", TriggerKey: "form:1", Data: map[string]string{"trigger.person": w.member.String(), "trigger.place": w.channel.String()},
			})
			if err != nil {
				t.Fatal(err)
			}
			w.work()
			if posts := w.chat.posted(); (len(posts) == 0) != leaves || (w.run(r.ID).State == workflows.RunFailed) != leaves {
				t.Errorf("posts %+v, run %+v", posts, w.run(r.ID).Run)
			}
		})
	}
}

// A command that works everywhere is answered by its post; what a later
// step tells its caller comes as a direct message, also after a wait.
func TestAnEverywhereCommandTellsItsCallerAfterItsAnswer(t *testing.T) {
	w := newWorld(t)
	w.workspace(`{"trigger":{"kind":"command","command":"who","everywhere":true,"visibility":"private"},"steps":[
		{"id":"ok","kind":"post","answer":true,"text":"I look it up"},
		{"id":"later","kind":"wait","minutes":1},
		{"id":"tell","kind":"tell","text":"On call: Ann"}]}`)
	got, ok, err := w.runs.Commands().Run(w.as(w.member), w.at(w.member, w.channel), module.SlashRun{Name: "who"})
	if err != nil || !ok || got.Visibility != module.SlashPrivate || got.Markdown != "I look it up" {
		t.Fatalf("answered %+v %v %v", got, ok, err)
	}
	w.work()
	w.later(time.Minute)
	if posts := w.chat.posted(); len(posts) != 1 || posts[0].text != "On call: Ann" || posts[0].channel == w.channel {
		t.Errorf("posts %+v", posts)
	}
}
