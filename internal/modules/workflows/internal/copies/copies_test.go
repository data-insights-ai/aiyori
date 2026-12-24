// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package copies_test

import (
	"encoding/json/v2"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

// Every kind becomes a workflow of its id that the catalog accepts as
// ADR 0037's table says, owned as its source was and paused as it
// paused, and its source is marked copied; an integration's account is
// its workflow's, and adopted.
func TestEveryKindBecomesItsWorkflow(t *testing.T) {
	id := ids(12)
	channel, owner, account, agentID, person := id[0], id[1], id[2], id[3], id[4]
	src := &sources{
		hooks: []integrations.Integration{
			{ID: id[5], Kind: integrations.KindIncoming, Name: "Alerts", ChannelID: channel, AccountID: account,
				URL: "https://ops.example.org/answers", CreatedBy: owner, Overrides: true},
			{ID: id[6], Kind: integrations.KindOutgoing, Name: "CI", ChannelID: channel, AccountID: account, URL: "https://ci.example.org/hook",
				TriggerWords: []string{"deploy", "c++"}, CreatedBy: owner, PausedAt: &now},
		},
		rules: []module.CopiedRule{
			{ID: id[7], ChannelID: channel, AgentID: agentID, CreatedBy: owner, Name: "Triage", Kind: "message", Words: []string{"bug"},
				Pattern: "^err", SenderID: person, Instruction: "Triage it."},
			{ID: id[8], ChannelID: channel, AgentID: agentID, CreatedBy: owner, Name: "Files", Kind: "file", Instruction: "Sum it up."},
			{ID: id[9], ChannelID: channel, AgentID: agentID, CreatedBy: owner, Name: "Welcome", Kind: "member", Instruction: "Greet.", Paused: true},
			{ID: id[10], ChannelID: channel, AgentID: agentID, Name: "Chase", Kind: "actionItem", AfterMinutes: 60},
		},
		tasks: []module.CopiedTask{{ID: id[11], AgentID: agentID, UserID: person, Instruction: "Plan my week\nin detail",
			Repeat: "weekly", TimeZone: "Europe/Vienna", RunAt: time.Date(2026, 12, 21, 7, 30, 0, 0, time.UTC), ChannelID: channel}},
	}
	store := &workflowstest.Store{}
	n, err := newCopy(store, src).Copy(t.Context())
	// Seven copied; the rule of an erased creator, held, pauses its source.
	if err != nil || n != 7 || !slices.Equal(src.sets, []set{{id[10], module.CopySourcePaused, uuid.UUID{}}}) {
		t.Fatalf("copied %d, set %v: %v", n, src.sets, err)
	}
	want := map[uuid.UUID]struct {
		trigger string
		enabled bool
		owner   uuid.UUID
	}{
		id[5]: {"webhook", true, owner}, id[6]: {"message", false, owner}, id[7]: {"message", true, owner}, id[8]: {"message", true, owner},
		id[9]: {"member", false, owner}, id[10]: {"recordChanged", false, uuid.UUID{}}, id[11]: {"schedule", true, person},
	}
	for source, w := range want {
		got, err := store.Workflow(t.Context(), source)
		if err != nil {
			t.Fatalf("%s: %v", source, err)
		}
		checked := definition.Check(got.Definition)
		if len(checked.Problems) != 0 || got.Personal() && len(checked.Unplaced) != 0 {
			t.Errorf("%s: %s: %+v %v", got.Name, got.Definition, checked.Problems, checked.Unplaced)
		}
		if definition.TriggerKindOf(got.Definition) != w.trigger || got.Enabled != w.enabled || got.OwnerID != w.owner {
			t.Errorf("%s: %+v", got.Name, got)
		}
		if !slices.Contains(src.copied, source) {
			t.Errorf("%s not marked copied", got.Name)
		}
	}
	hook, err := store.Workflow(t.Context(), id[6])
	if err != nil || hook.AccountID != account || hook.ChannelID != channel || hook.PausedReason != workflows.ErrorOwnerLost {
		t.Errorf("the outgoing webhook's workflow: %+v %v", hook, err)
	}
	if !slices.Equal(src.adopted, []uuid.UUID{account, account}) {
		t.Errorf("adopted %v", src.adopted)
	}
	checkTask(t, store, id[11], dms[agentID], channel)
	incoming, err := store.Workflow(t.Context(), id[5])
	if err != nil || !strings.Contains(string(incoming.Definition), `"overrides":true`) {
		t.Errorf("the incoming webhook's name of its own: %s %v", incoming.Definition, err)
	}
}

// checkTask: a weekly task at 07:30 UTC on a Monday runs Mondays at 08:30
// in Vienna, in the direct conversation dm, reading the channel it read,
// named by its first line.
func checkTask(t *testing.T, store *workflowstest.Store, id, dm, reads uuid.UUID) {
	t.Helper()
	task, err := store.Workflow(t.Context(), id)
	var def struct {
		Trigger struct {
			Times    []string `json:"times"`
			Weekdays []string `json:"weekdays"`
		} `json:"trigger"`
		Steps []struct {
			Place string `json:"place"`
			Reads string `json:"reads"`
		} `json:"steps"`
	}
	if err == nil {
		err = json.Unmarshal(task.Definition, &def)
	}
	if err != nil || !task.Personal() || task.Name != "Plan my week" || !slices.Equal(def.Trigger.Times, []string{"08:30"}) ||
		!slices.Equal(def.Trigger.Weekdays, []string{"mon"}) || def.Steps[0].Place != dm.String() || def.Steps[0].Reads != reads.String() {
		t.Errorf("the task's workflow: %+v %s %v", task, task.Definition, err)
	}
}

// A copy that runs again adds nothing; a name taken in the channel gets
// the first number free.
func TestACopyRunsAgainAndTakesAFreeName(t *testing.T) {
	id := ids(4)
	channel, owner := id[0], id[1]
	hook := integrations.Integration{ID: id[2], Kind: integrations.KindIncoming, Name: "Alerts", ChannelID: channel, AccountID: id[3], CreatedBy: owner}
	store := &workflowstest.Store{}
	taken := workflows.Workflow{ID: uuid.NewV7(), Scope: workflows.ScopeChannel, ChannelID: channel, OwnerID: owner, Name: "Alerts", Version: 1,
		Definition: []byte(`{"trigger":{"kind":"member"},"steps":[{"id":"a","kind":"wait","minutes":1}]}`), CreatedAt: now}
	if err := store.Insert(t.Context(), taken, 50, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	src := &sources{hooks: []integrations.Integration{hook}}
	c := newCopy(store, src)
	if _, err := c.Copy(t.Context()); err != nil {
		t.Fatal(err)
	}
	list, err := store.Workflows(t.Context(), channel)
	if err != nil || len(list) != 2 {
		t.Fatalf("workflows %+v %v", list, err)
	}
	got, err := store.Workflow(t.Context(), hook.ID)
	if err != nil || got.Name != "Alerts (2)" {
		t.Errorf("copy %+v %v", got, err)
	}
	n, err := c.Copy(t.Context())
	if err != nil || n != 0 {
		t.Errorf("again: copied %d: %v", n, err)
	}
}

// A recurring task of a person who may no longer sign in is copied
// paused, as it ran no more for them.
func TestATaskOfAPersonGoneIsCopiedPaused(t *testing.T) {
	id := ids(3)
	src := &sources{gone: id[1], tasks: []module.CopiedTask{{ID: id[0], AgentID: id[2], UserID: id[1], Instruction: "Report", Repeat: "daily", RunAt: now}}}
	store := &workflowstest.Store{}
	if _, err := newCopy(store, src).Copy(t.Context()); err != nil {
		t.Fatal(err)
	}
	got, err := store.Workflow(t.Context(), id[0])
	if err != nil || got.Enabled || got.PausedReason != workflows.ErrorOwnerLost || !slices.Contains(src.copied, id[0]) {
		t.Errorf("%+v %v", got, err)
	}
}

// A recurring task an agent set without the person's yes, or one a key
// bounded, is copied paused for them to check: as a workflow
// it would act on their full access.
func TestABoundedTaskIsCopiedForReview(t *testing.T) {
	id := ids(3)
	src := &sources{tasks: []module.CopiedTask{{ID: id[0], AgentID: id[2], UserID: id[1], Instruction: "Report", Repeat: "daily", RunAt: now, Bounded: true}}}
	store := &workflowstest.Store{}
	if _, err := newCopy(store, src).Copy(t.Context()); err != nil {
		t.Fatal(err)
	}
	got, err := store.Workflow(t.Context(), id[0])
	if err != nil || got.Enabled || got.PausedReason != workflows.ErrorReview {
		t.Errorf("%+v %v", got, err)
	}
	// Its person hears of it, and it waits in their Waiting for you list.
	notices := store.Notices()
	if len(notices) != 1 || notices[0].Recipients[0].UserID != id[1] || notices[0].Recipients[0].Source != workflows.SourceWorkflowPaused {
		t.Errorf("notices %+v", notices)
	}
	waits, err := store.Reviewing(t.Context(), id[1], uuid.UUID{}, time.Time{}, uuid.UUID{}, 10)
	if err != nil || len(waits) != 1 || waits[0].WorkflowID != id[0] {
		t.Errorf("waits %+v %v", waits, err)
	}
}

// A registered command becomes a workspace workflow whose command works
// in every channel, as it did, posting as its account, its calls
// confirmed by the upgrade, as it ran before; it runs at once.
func TestACommandBecomesAWorkspaceWorkflowEverywhere(t *testing.T) {
	store := &workflowstest.Store{}
	admin, account, id := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	src := &sources{hooks: []integrations.Integration{{
		ID: id, Kind: integrations.KindCommand, Name: "deploy", Description: "Deploy a branch", AccountID: account,
		URL: "https://ci.example.org/deploy", Visibility: module.SlashPrivate, CreatedBy: admin, Privileged: true, ArgumentHint: "[branch]",
	}}}
	if _, err := newCopy(store, src).Copy(t.Context()); err != nil {
		t.Fatal(err)
	}
	got, err := store.Workflow(t.Context(), id)
	if err != nil || !got.Workspace() || !got.Enabled || got.AccountID != account || got.OwnerID != (uuid.UUID{}) || got.Name != "Deploy a branch" {
		t.Fatalf("the command's workflow: %+v %v", got, err)
	}
	checked := definition.Check(got.Definition)
	on, visibility := definition.EverywhereOf(got.Definition)
	if len(checked.Problems) != 0 || !on || visibility != "private" || definition.CommandOf(got.Definition) != "deploy" ||
		definition.ArgumentHintOf(got.Definition) != "[branch]" {
		t.Errorf("definition %s: %+v", got.Definition, checked.Problems)
	}
	by, err := store.ConfirmedBy(t.Context(), id, 1)
	if err != nil || !slices.Equal(by, []uuid.UUID{workflows.ByUpgrade}) || !slices.Contains(src.copied, id) || !slices.Equal(src.adopted, []uuid.UUID{account}) {
		t.Errorf("confirmed by %v, copied %v, adopted %v: %v", by, src.copied, src.adopted, err)
	}
}

// A rule's copy whose owner reads its public channel as no member keeps
// running, and so does its source: only a webhook pauses for a creator who
// is no member.
func TestARulesSourceStaysActiveForAnOwnerWhoIsNoMember(t *testing.T) {
	src, id := pausedRule()
	src.rules[0].Paused = false
	c, _, _ := copied(t, src)
	src.outside = []uuid.UUID{src.rules[0].CreatedBy}
	round(t, c)
	round(t, c)
	if got := src.state(id); got != module.CopySourceActive {
		t.Errorf("%q; want it active", got)
	}
}

// Each copy the upgrade stores is audited as a workflow created by no
// one, naming its source, so an admin sees where a workflow came from; a
// round that copies nothing records nothing.
func TestEveryCopyIsAudited(t *testing.T) {
	id := ids(5)
	channel, owner, account := id[0], id[1], id[2]
	src := &sources{
		hooks: []integrations.Integration{{ID: id[3], Kind: integrations.KindIncoming, Name: "Alerts", ChannelID: channel,
			AccountID: account, CreatedBy: owner}},
		rules: []module.CopiedRule{{ID: id[4], ChannelID: channel, AgentID: owner, CreatedBy: owner, Name: "Files", Kind: "file",
			Instruction: "Sum it up."}},
	}
	c := newCopy(&workflowstest.Store{}, src)
	round(t, c)
	round(t, c)
	entries := src.audit.Entries()
	want := map[string]string{id[3].String(): "incoming", id[4].String(): "eventRule"}
	if len(entries) != len(want) {
		t.Fatalf("recorded %+v", entries)
	}
	for _, e := range entries {
		source := strings.TrimPrefix(e.Target, "workflows/")
		if e.Action != audit.WorkflowCreated || e.Actor != (uuid.UUID{}) || e.Details["source"] != want[source] ||
			e.Details["channelId"] != channel.String() {
			t.Errorf("recorded %+v", e)
		}
	}
}
