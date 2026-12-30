// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

const (
	standupCommand = `{"trigger":{"kind":"command","command":"standup"},"steps":[{"id":"say","kind":"post","text":"Standup: {{trigger.text}}"}]}`
	triageCommand  = `{"trigger":{"kind":"command","command":"triage"},"steps":[{"id":"say","kind":"post","text":"Triage"}]}`
	buttonOnly     = `{"trigger":{"kind":"command","label":"Go"},"steps":[{"id":"say","kind":"post","text":"Go"}]}`
)

// at is where a person types a command: the channel as they see it.
func (w *world) at(person, channelID uuid.UUID) module.SlashContext {
	w.t.Helper()
	c, err := w.chat.Channel(w.as(person), channelID)
	if err != nil {
		w.t.Fatal(err)
	}
	return module.SlashContext{Caller: identity.Principal{UserID: person, Role: identity.RoleMember}, Channel: c}
}

func names(list []module.SlashCommand) []string {
	out := make([]string, len(list))
	for i, c := range list {
		out[i] = c.Name
	}
	return out
}

// The menu in a channel lists the commands of its enabled workflows: its
// own, then the workspace workflows its labels bring, each described by
// its name and as a workflow's; a disabled one and one with only a button
// are not there.
func TestTheMenuListsTheChannelsCommandWorkflows(t *testing.T) {
	w := newWorld(t)
	standup := w.create(standupCommand)
	triage := w.workspace(triageCommand)
	w.create(buttonOnly)
	off := w.create(`{"trigger":{"kind":"command","command":"off"},"steps":[{"id":"say","kind":"post","text":"Off"}]}`)
	_, err := w.defs.Update(w.as(w.owner), off.ID, workflows.Change{Version: 1, Enabled: new(false)})
	if err != nil {
		t.Fatal(err)
	}
	list, err := w.runs.Commands().Commands(w.as(w.member), w.at(w.member, w.channel))
	if err != nil || !slices.Equal(names(list), []string{"standup", "triage"}) {
		t.Fatalf("menu: %+v %v", list, err)
	}
	got := list[0]
	if got.Source != module.SlashWorkflow || got.Description != standup.Name || got.ArgumentHint != "[text]" {
		t.Errorf("standup: %+v", got)
	}
	got = list[1]
	if got.Description != triage.Name || got.ArgumentHint != "" {
		t.Errorf("triage: %+v", got)
	}
	// The second channel has the label too, and no workflow of its own.
	there, err := w.runs.Commands().Commands(w.as(w.owner), w.at(w.owner, w.second))
	if err != nil || !slices.Equal(names(there), []string{"triage"}) {
		t.Errorf("menu there: %+v %v", there, err)
	}
}

// Typing a workflow's command starts its run as the person who typed it,
// with the text after the name as the trigger's text: the run acts for
// the workflow's owner, and its post comes as its step acts.
func TestTypingTheCommandStartsARunAsThePersonWhoTypedIt(t *testing.T) {
	w := newWorld(t)
	standup := w.create(standupCommand)
	result, ok, err := w.runs.Commands().Run(w.as(w.member), w.at(w.member, w.channel), module.SlashRun{Name: "standup", Arguments: "all green"})
	if err != nil || !ok || result.Visibility != module.SlashPublic || result.WorkflowRunID == (uuid.UUID{}) {
		t.Fatalf("run: %+v %v %v", result, ok, err)
	}
	w.work()
	d := w.run(result.WorkflowRunID)
	if d.WorkflowID != standup.ID || d.StartedBy != w.member || d.Trigger != "command" || d.State != workflows.RunSucceeded ||
		d.Data["trigger.text"] != "all green" || d.Data["trigger.person"] != w.member.String() {
		t.Errorf("run: %+v", d.Run)
	}
	posted := w.chat.posted()
	if len(posted) != 1 || posted[0].text != "Standup: all green" || posted[0].channel != w.channel {
		t.Errorf("posted: %+v", posted)
	}
	_, ok, err = w.runs.Commands().Run(w.as(w.member), w.at(w.member, w.channel), module.SlashRun{Name: "unknown"})
	if ok || err != nil {
		t.Errorf("a name no workflow has is another source's: %v %v", ok, err)
	}
}

// A command typed in a thread asks and answers there, unless a step says
// the channel, so the agent it asks reads that thread.
func TestACommandTypedInAThreadRunsThere(t *testing.T) {
	for mode, inThread := range map[string]bool{"": true, "run": true, "trigger": true, "beside": true, "none": false} {
		w := newWorld(t)
		root, err := w.chat.Post(w.as(w.member), w.channel, chat.NewMessage{ID: uuid.NewV7(), Markdown: "Which title?"})
		if err != nil {
			t.Fatal(err)
		}
		agent, thread := w.outside.agent, ""
		w.accounts.kinds[agent] = identity.KindService
		w.chat.join(w.channel, agent)
		if mode != "" {
			thread = `,"thread":"` + mode + `"`
		}
		w.create(`{"trigger":{"kind":"command","command":"ask-grok"},"steps":[
		  {"id":"a","kind":"agent","agentId":"` + agent.String() + `","instruction":"Help"` + thread + `},
		  {"id":"say","kind":"post","text":"Said: {{steps.a.text}}"` + thread + `}]}`)
		_, ok, err := w.runs.Commands().Run(w.as(w.member), w.at(w.member, w.channel), module.SlashRun{Name: "ask-grok", ThreadRootID: root.ID})
		if err != nil || !ok {
			t.Fatalf("%q: %v %v", mode, ok, err)
		}
		w.work()
		asked := w.chat.posts[len(w.chat.posts)-1]
		want := uuid.UUID{}
		if inThread {
			want = root.ID
		}
		if asked.root != want || !strings.Contains(asked.text, "Help") {
			t.Fatalf("%q: asked %+v, want it in %s", mode, asked, want)
		}
		answerIn := asked.root
		if !inThread {
			answerIn = asked.id
		}
		w.agentPosts(answerIn, "the second")
		if said := w.chat.posts[len(w.chat.posts)-1]; said.text != "Said: the second" || said.root != want {
			t.Errorf("%q: said %+v, want it in %s", mode, said, want)
		}
	}
}

// A system message takes no replies, so a command naming it as its thread
// is refused: its run would lose the workflow its place and pause it.
func TestACommandInNoThreadIsRefused(t *testing.T) {
	w := newWorld(t)
	line := w.chat.message(w.channel, w.member, "", identity.KindPerson)
	joined := w.chat.messages[line]
	joined.System = &chat.System{Kind: chat.SystemJoined}
	w.chat.messages[line] = joined
	wf := w.create(`{"trigger":{"kind":"command","command":"say"},"steps":[{"id":"a","kind":"post","text":"Hello"}]}`)
	_, _, err := w.runs.Commands().Run(w.as(w.member), w.at(w.member, w.channel), module.SlashRun{Name: "say", ThreadRootID: line})
	if !errors.Is(err, chat.ErrSystemMessage) {
		t.Errorf("a command under a system message: %v", err)
	}
	w.work()
	now, err := w.defs.Get(w.as(w.owner), wf.ID)
	if err != nil || !now.Enabled || len(w.chat.posted()) != 0 {
		t.Errorf("the workflow %+v, %v", now, err)
	}
}

// Where the command's thread went before the run asked, the question at
// the top starts the thread the run goes on in.
func TestACommandWhoseThreadWentGoesOnUnderItsQuestion(t *testing.T) {
	w := newWorld(t)
	root := w.chat.message(w.channel, w.member, "Which title?", identity.KindPerson)
	agent := w.outside.agent
	w.accounts.kinds[agent] = identity.KindService
	w.chat.join(w.channel, agent)
	w.create(`{"trigger":{"kind":"command","command":"ask-grok"},"steps":[
	  {"id":"a","kind":"agent","agentId":"` + agent.String() + `","instruction":"Help"},
	  {"id":"say","kind":"post","text":"Said: {{steps.a.text}}"}]}`)
	_, _, err := w.runs.Commands().Run(w.as(w.member), w.at(w.member, w.channel), module.SlashRun{Name: "ask-grok", ThreadRootID: root})
	if err != nil {
		t.Fatal(err)
	}
	gone := w.chat.messages[root]
	gone.DeletedAt = &w.now
	w.chat.messages[root] = gone
	w.work()
	asked := w.chat.posts[len(w.chat.posts)-1]
	w.agentPosts(asked.id, "the second")
	if said := w.chat.posts[len(w.chat.posts)-1]; asked.root != (uuid.UUID{}) || said.text != "Said: the second" || said.root != asked.id {
		t.Errorf("asked %+v, said %+v; want it under the question", asked, said)
	}
}

// Where another question to the agent waits in the command's thread, this
// one goes to the top, and what the run says after it to the thread.
func TestACommandsRunComesBackToItsThread(t *testing.T) {
	w := newWorld(t)
	root, err := w.chat.Post(w.as(w.member), w.channel, chat.NewMessage{ID: uuid.NewV7(), Markdown: "Which title?"})
	if err != nil {
		t.Fatal(err)
	}
	agent := w.outside.agent
	w.accounts.kinds[agent] = identity.KindService
	w.chat.join(w.channel, agent)
	w.create(`{"trigger":{"kind":"command","command":"ask-grok"},"steps":[
	  {"id":"a","kind":"agent","agentId":"` + agent.String() + `","instruction":"Help"},
	  {"id":"say","kind":"post","text":"Said: {{steps.a.text}}"}]}`)
	for range 2 {
		_, _, err := w.runs.Commands().Run(w.as(w.member), w.at(w.member, w.channel), module.SlashRun{Name: "ask-grok", ThreadRootID: root.ID})
		if err != nil {
			t.Fatal(err)
		}
		w.work()
	}
	second := w.chat.posts[len(w.chat.posts)-1]
	if second.root != (uuid.UUID{}) {
		t.Fatalf("the second question: %+v, want it at the top", second)
	}
	w.agentPosts(second.id, "for the second")
	if said := w.chat.posts[len(w.chat.posts)-1]; said.text != "Said: for the second" || said.root != root.ID {
		t.Errorf("said %+v, want it in the command's thread", said)
	}
}

// A workspace workflow's command starts its run in the channel it was
// typed in; paused there, it leaves that channel's menu, and typing it
// is refused as startWorkflowRun refuses it, while the other channel
// keeps it.
func TestAWorkspaceCommandRunsInItsChannelUnlessPausedThere(t *testing.T) {
	w := newWorld(t)
	triage := w.workspace(triageCommand)
	result, ok, err := w.runs.Commands().Run(w.as(w.owner), w.at(w.owner, w.second), module.SlashRun{Name: "triage"})
	if err != nil || !ok {
		t.Fatalf("run: %v %v", ok, err)
	}
	w.work()
	d := w.run(result.WorkflowRunID)
	if d.ChannelID != w.second || d.StartedBy != w.owner {
		t.Errorf("run: %+v", d.Run)
	}
	if err := w.defs.Pause(context.Background(), triage.InChannel(w.channel), workflows.PauseFailures, w.now); err != nil {
		t.Fatal(err)
	}
	list, err := w.runs.Commands().Commands(w.as(w.member), w.at(w.member, w.channel))
	if err != nil || len(list) != 0 {
		t.Errorf("menu where it paused: %+v %v", list, err)
	}
	_, ok, err = w.runs.Commands().Run(w.as(w.member), w.at(w.member, w.channel), module.SlashRun{Name: "triage"})
	if !ok || !errors.Is(err, workflows.ErrConflict) {
		t.Errorf("typed where it paused: %v %v", ok, err)
	}
	there, err := w.runs.Commands().Commands(w.as(w.owner), w.at(w.owner, w.second))
	if err != nil || !slices.Equal(names(there), []string{"triage"}) {
		t.Errorf("menu elsewhere: %+v %v", there, err)
	}
}

// The command keeps startWorkflowRun's limits: a run past the runs per
// hour is skipped, and named, as startWorkflowRun returns it.
func TestTheCommandKeepsTheRunsPerHour(t *testing.T) {
	w := newWorld(t)
	w.channelLimits(func(l *workflows.ChannelLimits) { l.Values.RunsPerHour = new(1) })
	w.create(standupCommand)
	var states []workflows.RunState
	for range 2 {
		result, _, err := w.runs.Commands().Run(w.as(w.member), w.at(w.member, w.channel), module.SlashRun{Name: "standup"})
		if err != nil {
			t.Fatal(err)
		}
		states = append(states, w.run(result.WorkflowRunID).State)
		w.now = w.now.Add(time.Second)
	}
	if states[1] != workflows.RunSkipped {
		t.Errorf("states: %v", states)
	}
}

// An archived channel runs nothing, so its menu lists no workflow's
// command.
func TestAnArchivedChannelListsNoWorkflowCommand(t *testing.T) {
	w := newWorld(t)
	w.create(standupCommand)
	w.chat.mu.Lock()
	w.chat.archived[w.channel] = true
	w.chat.mu.Unlock()
	list, err := w.runs.Commands().Commands(w.as(w.member), w.at(w.member, w.channel))
	if err != nil || len(list) != 0 {
		t.Errorf("menu: %+v %v", list, err)
	}
}

// An API key reaches a workflow's command only with the workflows'
// scopes, as listWorkflows and startWorkflowRun: without workflow:read it
// lists none and its name is another source's; with it alone typing one
// is refused; with workflow:write too the run starts.
func TestAKeyNeedsTheWorkflowsScopesForTheirCommands(t *testing.T) {
	w := newWorld(t)
	w.create(standupCommand)
	for _, c := range []struct {
		scopes          []string
		listed, started bool
		refused         bool
	}{
		{scopes: []string{identity.ScopeChatRead, identity.ScopeChatWrite}},
		{scopes: []string{identity.ScopeWorkflowRead}, listed: true, refused: true},
		{scopes: []string{identity.ScopeWorkflowRead, identity.ScopeWorkflowWrite}, listed: true, started: true},
	} {
		key := identity.Principal{UserID: w.member, Role: identity.RoleMember, KeyID: uuid.NewV7(), Scopes: c.scopes}
		ctx := identity.WithPrincipal(context.Background(), key)
		at := w.at(w.member, w.channel)
		at.Caller = key
		list, err := w.runs.Commands().Commands(ctx, at)
		if err != nil || (len(list) == 1) != c.listed {
			t.Errorf("%v: menu %+v %v", c.scopes, list, err)
		}
		result, ok, err := w.runs.Commands().Run(ctx, at, module.SlashRun{Name: "standup"})
		switch {
		case c.refused && (!ok || !errors.Is(err, workflows.ErrForbidden)):
			t.Errorf("%v: refused %v %v", c.scopes, ok, err)
		case c.started && (err != nil || result.WorkflowRunID == (uuid.UUID{})):
			t.Errorf("%v: started %+v %v", c.scopes, result, err)
		case !c.listed && (ok || err != nil):
			t.Errorf("%v: not ours %v %v", c.scopes, ok, err)
		}
	}
}

// The names the workflows hold against other sources are the commands of
// the enabled workspace workflows, which admins manage: a channel's
// workflow reserves no name for the workspace, and an admin's integration
// registered under its command runs there instead (CommandShadowed).
func TestTheWorkflowsNamesAreTheWorkspaceWorkflowsCommands(t *testing.T) {
	w := newWorld(t)
	w.create(standupCommand)
	w.workspace(triageCommand)
	got, err := w.runs.Commands().Names(context.Background())
	if err != nil || !slices.Equal(got, []string{"triage"}) {
		t.Errorf("names: %v %v", got, err)
	}
}

// The first agent a command's run asks where it was typed shows who typed
// what, in the thread or at the top: an agent outside in the question, a
// hosted one in its answer. A second question, one in another channel and
// what no person typed show none.
func TestTheQuestionOfACommandShowsWhatWasTyped(t *testing.T) {
	w := newWorld(t)
	agent := w.outside.agent
	w.accounts.kinds[agent] = identity.KindService
	w.chat.join(w.channel, agent)
	w.chat.join(w.second, agent)
	ask := func(id, extra string) string {
		return `{"id":"` + id + `","kind":"agent","agentId":"` + agent.String() + `","instruction":"Help"` + extra + `}`
	}
	root := w.chat.message(w.channel, w.member, "Which title?", identity.KindPerson)
	typed := func(command, steps string) post {
		w.create(`{"trigger":{"kind":"command","command":"` + command + `"},"steps":[` + steps + `]}`)
		_, _, err := w.runs.Commands().Run(w.as(w.member), w.at(w.member, w.channel),
			module.SlashRun{Name: command, Arguments: "find a title", ThreadRootID: root})
		if err != nil {
			t.Fatal(err)
		}
		w.work()
		return w.chat.posts[len(w.chat.posts)-1]
	}
	first := typed("ask-grok", ask("a", "")+","+ask("b", ""))
	if c := first.command; c == nil || c.UserID != w.member || c.Text != "/ask-grok find a title" || c.Workflow == "" {
		t.Errorf("the question shows %+v", c)
	}
	w.agentPosts(root, "Done")
	if second := w.chat.posts[len(w.chat.posts)-1]; second.id == first.id || second.author == agent || second.command != nil {
		t.Errorf("the second question %+v shows the command again", second)
	}
	if there := typed("ask-there", ask("a", `,"place":"`+w.second.String()+`"`)); there.channel != w.second || there.command != nil {
		t.Errorf("the question in another channel %+v", there)
	}
	_, woken := w.startAssistant("release 7")
	if woken.Command != nil {
		t.Errorf("a start nobody typed shows %+v", woken.Command)
	}
}

// What a message shows as a person's words is what they typed, whatever the
// workflow is called when its step runs; an agent's call shows none.
func TestACommandShownIsTheOneTyped(t *testing.T) {
	w := newWorld(t)
	w.chat.join(w.channel, w.bot)
	def := func(command string) string {
		return `{"trigger":{"kind":"command","command":"` + command + `"},"steps":[{"id":"w","kind":"wait","minutes":5},` +
			`{"id":"a","kind":"agent","agentId":"` + w.bot.String() + `","instruction":"Help"}]}`
	}
	wf := w.create(def("deploy"))
	robot := uuid.NewV7()
	w.accounts.kinds[robot] = identity.KindService
	w.chat.join(w.channel, robot)
	for _, by := range []uuid.UUID{w.member, robot} {
		_, _, err := w.runs.Commands().Run(w.as(by), w.at(by, w.channel), module.SlashRun{Name: "deploy", Arguments: "prod"})
		if err != nil {
			t.Fatal(err)
		}
	}
	w.work()
	renamed := wf
	renamed.Name, renamed.Definition = "Farewell", []byte(def("i-resign"))
	renamed.Version++
	if err := w.store.Update(t.Context(), renamed, wf, true, w.owner, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	w.now = w.now.Add(6 * time.Minute)
	_, err := w.store.WakeRuns(t.Context(), w.now, 10)
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	shown := map[uuid.UUID]string{}
	for _, r := range w.chat.woken() {
		if r.Command != nil {
			shown[r.Command.UserID] = r.Command.Text + " by " + r.Command.Workflow
		}
	}
	if want := map[uuid.UUID]string{w.member: "/deploy prod by " + wf.Name}; !maps.Equal(shown, want) {
		t.Errorf("shown %v, want %v", shown, want)
	}
}

// Once the account of the person who typed it is erased, a waiting run
// shows no command: there is nobody to show it under.
func TestACommandOfAnErasedPersonIsNotShown(t *testing.T) {
	w := newWorld(t)
	w.chat.join(w.channel, w.bot)
	w.create(`{"trigger":{"kind":"command","command":"deploy"},"steps":[{"id":"w","kind":"wait","minutes":5},` +
		`{"id":"a","kind":"agent","agentId":"` + w.bot.String() + `","instruction":"Help"}]}`)
	_, _, err := w.runs.Commands().Run(w.as(w.member), w.at(w.member, w.channel), module.SlashRun{Name: "deploy", Arguments: "prod"})
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	_, _, err = w.store.ErasePerson(t.Context(), w.member, w.now, workflowstest.NoHolds)
	if err != nil {
		t.Fatal(err)
	}
	w.now = w.now.Add(6 * time.Minute)
	_, err = w.store.WakeRuns(t.Context(), w.now, 10)
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	woken := w.chat.woken()
	if len(woken) != 1 || woken[0].Command != nil {
		t.Errorf("woken %+v, want once and without a command", woken)
	}
}
