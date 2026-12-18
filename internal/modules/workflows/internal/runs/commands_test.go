// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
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

// The names the workflows have are the commands of the enabled ones, of
// either scope, so another source does not take one: an integration
// registered later would run instead.
func TestTheWorkflowsNamesAreTheEnabledOnesCommands(t *testing.T) {
	w := newWorld(t)
	w.create(standupCommand)
	w.workspace(triageCommand)
	off := w.create(`{"trigger":{"kind":"command","command":"off"},"steps":[{"id":"say","kind":"post","text":"Off"}]}`)
	_, err := w.defs.Update(w.as(w.owner), off.ID, workflows.Change{Version: 1, Enabled: new(false)})
	if err != nil {
		t.Fatal(err)
	}
	got, err := w.runs.Commands().Names(context.Background())
	slices.Sort(got)
	if err != nil || !slices.Equal(got, []string{"standup", "triage"}) {
		t.Errorf("names: %v %v", got, err)
	}
}
