// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// deployCommand is a registered command's copy: it works everywhere,
// calls with today's payload and answers with the reply.
// deploy is a confirmed copy of a registered command.
func (w *world) deploy(visibility string) workflows.Workflow {
	w.t.Helper()
	return w.deployWith(deployCommand(visibility))
}

func (w *world) deployWith(def string) workflows.Workflow {
	w.t.Helper()
	w.accounts.mu.Lock()
	w.accounts.admins = map[uuid.UUID]bool{w.admin: true}
	w.accounts.mu.Unlock()
	wf := w.workspace(def)
	if _, err := w.defs.Confirm(w.as(w.admin), wf.ID, &wf.Version); err != nil {
		w.t.Fatal(err)
	}
	return wf
}

func deployCommand(visibility string) string {
	return `{"trigger":{"kind":"command","command":"deploy","everywhere":true,"visibility":"` + visibility + `"},"steps":[
	  {"id":"call","kind":"call","url":"https://ci.example.org/deploy","body":"event"},
	  {"id":"answer","kind":"post","text":"{{steps.call.reply}}","answer":true},
	  {"id":"after","kind":"post","text":"after"}]}`
}

// A copied command answers in the request as its registered command did:
// it calls with the caller's view of the place and thread, and its
// account posts the reply in the caller's thread, joining at its first
// answer; the steps after the answer run after the request.
func TestACommandThatWorksEverywhereAnswersInTheRequest(t *testing.T) {
	w := newWorld(t)
	wf := w.deploy("public")
	w.integrations.Answer = integrations.CallOutcome{Delivered: true, StatusCode: 200, Answer: []byte(`{"text":"Deployed"}`)}
	root := w.chat.message(w.channel, w.member, "ship it?", identity.KindPerson)
	run := module.SlashRun{Name: "deploy", Arguments: "prod", ThreadRootID: root}
	got, ok, err := w.runs.Commands().Run(w.as(w.member), w.at(w.member, w.channel), run)
	if err != nil || !ok || got.Visibility != module.SlashPublic {
		t.Fatalf("run: %+v %v %v", got, ok, err)
	}
	posts := w.chat.posted()
	if len(posts) != 1 || posts[0].id != got.MessageID || posts[0].text != "Deployed" || posts[0].root != root || posts[0].author != wf.AccountID {
		t.Fatalf("posts %+v; want the reply in the caller's thread", posts)
	}
	calls := w.integrations.Calls()
	var sent integrations.SlashCommandPayload
	if len(calls) != 1 || json.Unmarshal(calls[0].Body, &sent) != nil || sent.Arguments != "prod" || sent.ThreadRootID != root ||
		sent.UserID != w.member || sent.ChannelID != w.channel || sent.Visibility != "public" || sent.Command != "deploy" {
		t.Errorf("calls %+v, payload %+v", calls, sent)
	}
	w.work()
	if posts := w.chat.posted(); len(posts) != 2 || posts[1].text != "after" || posts[1].root != root {
		t.Errorf("posts %+v; want the step after the answer after the request, in its thread", posts)
	}
}

// A private command, an empty reply and a direct conversation answer the
// caller alone, and nothing is posted.
func TestACommandThatWorksEverywhereAnswersPrivately(t *testing.T) {
	w := newWorld(t)
	w.deploy("private")
	w.integrations.Answer = integrations.CallOutcome{Delivered: true, StatusCode: 200, Answer: []byte(`{"markdown":"Only you"}`)}
	got, _, err := w.runs.Commands().Run(w.as(w.member), w.at(w.member, w.channel), module.SlashRun{Name: "deploy"})
	if err != nil || got.Visibility != module.SlashPrivate || got.Markdown != "Only you" {
		t.Fatalf("private: %+v %v", got, err)
	}
	if posts := w.chat.posted(); len(posts) != 0 {
		t.Errorf("posts %+v", posts)
	}
	direct := uuid.NewV7()
	w.chat.members[direct] = map[uuid.UUID]chat.Role{w.member: chat.RoleMember, w.owner: chat.RoleMember}
	w.chat.kinds = map[uuid.UUID]chat.Kind{direct: chat.KindDirect}
	pub := w.workspace(`{"trigger":{"kind":"command","command":"status","everywhere":true},"steps":[
	  {"id":"answer","kind":"post","text":"All green","answer":true}]}`)
	got, _, err = w.runs.Commands().Run(w.as(w.member), w.at(w.member, direct), module.SlashRun{Name: "status"})
	if err != nil || got.Visibility != module.SlashPrivate || got.Markdown != "All green" {
		t.Errorf("a direct conversation: %+v %v", got, err)
	}
	if posts := w.chat.posted(); len(posts) != 0 {
		t.Errorf("%s posted %+v", pub.Name, posts)
	}
}

// fakeInvocations records the firings of commands and their closes;
// refuse refuses every firing, as one too deep.
type fakeInvocations struct {
	mu        sync.Mutex
	refuse    bool
	fired     []firing
	delivered map[uuid.UUID]bool
}

// firing is a command's invocation as FireCommand opened it.
type firing struct{ ID, Agent, Asker, Channel uuid.UUID }

func (f *fakeInvocations) FireCommand(_ context.Context, id, agent, asker, channel uuid.UUID) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fired = append(f.fired, firing{id, agent, asker, channel})
	return !f.refuse, nil
}

func (f *fakeInvocations) CommandDelivered(_ context.Context, id uuid.UUID, delivered bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.delivered == nil {
		f.delivered = map[uuid.UUID]bool{}
	}
	f.delivered[id] = delivered
	return nil
}

// A copied command is an invocation of its workflow's account by the
// caller, as its registered command was: open while it answers, closed
// as delivered once its call reached the service; one too deep in a
// chain of agents is refused and calls nothing.
func TestACommandThatWorksEverywhereIsAnInvocation(t *testing.T) {
	w := newWorld(t)
	wf := w.deploy("public")
	w.integrations.Answer = integrations.CallOutcome{Delivered: true, StatusCode: 200, Answer: []byte(`{"text":"Deployed"}`)}
	_, _, err := w.runs.Commands().Run(w.as(w.member), w.at(w.member, w.channel), module.SlashRun{Name: "deploy"})
	if err != nil {
		t.Fatal(err)
	}
	inv := w.invocations
	if len(inv.fired) != 1 {
		t.Fatalf("fired %+v", inv.fired)
	}
	f := inv.fired[0]
	if f.Agent != wf.AccountID || f.Asker != w.member || f.Channel != w.channel {
		t.Errorf("firing %+v", f)
	}
	if delivered, closed := inv.delivered[f.ID]; !closed || !delivered {
		t.Errorf("closed %v, delivered %v; want closed as delivered", closed, delivered)
	}
	inv.refuse = true
	_, _, err = w.runs.Commands().Run(w.as(w.member), w.at(w.member, w.channel), module.SlashRun{Name: "deploy"})
	if !errors.Is(err, workflows.ErrConflict) {
		t.Errorf("too deep: %v; want a conflict", err)
	}
	if calls := w.integrations.Calls(); len(calls) != 1 {
		t.Errorf("calls %d; want none past the depth", len(calls))
	}
}

// A copied command paused in a channel neither lists nor answers there,
// as a run of it there is refused; elsewhere it still does.
func TestACommandThatWorksEverywhereIsPausedWhereItPaused(t *testing.T) {
	w := newWorld(t)
	wf := w.deploy("public")
	paused, err := w.store.PauseIn(t.Context(), wf.ID, w.channel, workflows.PauseFailures, w.now, workflows.Event{WorkflowID: wf.ID})
	if err != nil || !paused {
		t.Fatalf("pause: %v %v", paused, err)
	}
	listed, err := w.runs.Commands().Commands(w.as(w.member), w.at(w.member, w.channel))
	if err != nil || slices.ContainsFunc(listed, func(c module.SlashCommand) bool { return c.Name == "deploy" }) {
		t.Errorf("menu %+v %v; want no /deploy where it paused", listed, err)
	}
	_, _, err = w.runs.Commands().Run(w.as(w.member), w.at(w.member, w.channel), module.SlashRun{Name: "deploy"})
	if !errors.Is(err, workflows.ErrConflict) || len(w.integrations.Calls()) != 0 || len(w.invocations.fired) != 0 {
		t.Errorf("run where paused: %v, %d calls; want a conflict and none", err, len(w.integrations.Calls()))
	}
	listed, err = w.runs.Commands().Commands(w.as(w.owner), w.at(w.owner, w.second))
	if err != nil || !slices.ContainsFunc(listed, func(c module.SlashCommand) bool { return c.Name == "deploy" }) {
		t.Errorf("menu elsewhere %+v %v", listed, err)
	}
}

// A copied command's calls are confirmed by the upgrade, as they ran
// before it: one whose registering admin is no admin any more answers,
// and nothing waits for them.
func TestACopiedCommandAnswersThoughItsAdminIsGone(t *testing.T) {
	w := newWorld(t)
	id := uuid.NewV7()
	wf := workflows.Workflow{
		ID: id, Scope: workflows.ScopeWorkspace, Name: "Deploy", Definition: []byte(deployCommand("private")),
		AccountID: uuid.NewV7(), CreatedAt: w.now, Enabled: true,
	}
	if _, err := w.store.InsertCopy(t.Context(), workflows.Copy{Workflow: wf, Confirmed: true, By: w.other}); err != nil {
		t.Fatal(err)
	}
	w.integrations.Answer = integrations.CallOutcome{Delivered: true, StatusCode: 200, Answer: []byte(`{"text":"Deployed"}`)}
	got, ok, err := w.runs.Commands().Run(w.as(w.member), w.at(w.member, w.channel), module.SlashRun{Name: "deploy"})
	if err != nil || !ok || got.Markdown != "Deployed" {
		t.Fatalf("run: %+v %v %v; want the answer, confirmed by the upgrade", got, ok, err)
	}
	waits, err := w.defs.Unconfirming(w.as(w.other), uuid.UUID{}, time.Time{}, uuid.UUID{}, 10)
	if err != nil || len(waits) != 0 {
		t.Errorf("waits for the former admin: %+v %v", waits, err)
	}
}

// A copied command's menu shows its own argument hint, as it did.
func TestACopiedCommandShowsItsOwnHint(t *testing.T) {
	w := newWorld(t)
	w.accounts.mu.Lock()
	w.accounts.admins = map[uuid.UUID]bool{w.admin: true}
	w.accounts.mu.Unlock()
	w.workspace(`{"trigger":{"kind":"command","command":"deploy","everywhere":true,"argumentHint":"[branch]"},"steps":[
	  {"id":"answer","kind":"post","text":"ok","answer":true}]}`)
	listed, err := w.runs.Commands().Commands(w.as(w.member), w.at(w.member, w.channel))
	i := slices.IndexFunc(listed, func(c module.SlashCommand) bool { return c.Name == "deploy" })
	if err != nil || i < 0 || listed[i].ArgumentHint != "[branch]" {
		t.Errorf("menu %+v %v; want /deploy [branch]", listed, err)
	}
}

// A command answered to the caller alone stays theirs: what an agent asked
// after the answer posts shows a public one, never a private one.
func TestAnAgentAskedByAPrivateCommandShowsItToNobody(t *testing.T) {
	for visibility, shows := range map[string]bool{"public": true, "private": false} {
		w := newWorld(t)
		agent := w.outside.agent
		w.accounts.mu.Lock()
		w.accounts.kinds[agent] = identity.KindService
		w.accounts.mu.Unlock()
		w.chat.join(w.channel, agent)
		wf := w.deployWith(strings.Replace(deployCommand(visibility), `{"id":"after","kind":"post","text":"after"}`,
			`{"id":"after","kind":"agent","agentId":"`+agent.String()+`","instruction":"Check it"}`, 1))
		w.integrations.Answer = integrations.CallOutcome{Delivered: true, StatusCode: 200, Answer: []byte(`{"text":"Deployed"}`)}
		w.chat.join(w.channel, wf.AccountID)
		_, _, err := w.runs.Commands().Run(w.as(w.member), w.at(w.member, w.channel), module.SlashRun{Name: "deploy", Arguments: "prod"})
		if err != nil {
			t.Fatal(err)
		}
		w.work()
		posts := w.chat.posted()
		if len(posts) == 0 {
			t.Fatalf("%s: nothing asked: %+v", visibility, w.onlyRun(wf).Run)
		}
		if asked := posts[len(posts)-1]; !strings.Contains(asked.text, "Check it") || (asked.command != nil) != shows {
			t.Errorf("%s: asked %+v, command %+v", visibility, asked, asked.command)
		}
	}
}
