// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/labels"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// labelSet answers the labels port from a table of the labels on each
// channel; OfChannel needs the caller to read the channel, as chat does.
type labelSet struct {
	chats chats
	names map[uuid.UUID]string
	on    map[uuid.UUID][]uuid.UUID
}

func (l labelSet) Label(_ context.Context, id uuid.UUID) (labels.Label, error) {
	name, ok := l.names[id]
	if !ok {
		return labels.Label{}, chat.ErrNotFound
	}
	return labels.Label{ID: id, Name: name}, nil
}

func (l labelSet) OfChannel(ctx context.Context, channelID uuid.UUID) ([]labels.Label, error) {
	if _, err := l.chats.Channel(ctx, channelID); err != nil {
		return nil, err
	}
	var out []labels.Label
	for _, id := range l.on[channelID] {
		out = append(out, labels.Label{ID: id, Name: l.names[id]})
	}
	return out, nil
}

// Places leaves out the encrypted channel, as chat does.
func (l labelSet) Places(_ context.Context, labelID uuid.UUID) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for channelID, ids := range l.on {
		encrypted := false
		for key, v := range l.chats {
			if key[0] == channelID && v.Encrypted {
				encrypted = true
			}
		}
		if slices.Contains(ids, labelID) && !encrypted {
			out = append(out, channelID)
		}
	}
	return out, nil
}

func (w world) workspace(def string) workflows.Request {
	return workflows.Request{Scope: workflows.ScopeWorkspace, LabelID: w.customer, Name: "Weekly report", Definition: []byte(def)}
}

const report = `{"trigger":{"kind":"schedule","everyMinutes":60},"steps":[{"id":"tell","kind":"post","text":"Weekly report"}]}`

func TestAdminsCreateAWorkspaceWorkflowWhosePlaceIsALabel(t *testing.T) {
	w := newWorld(t)
	if _, err := w.s.Create(w.as(w.owner), w.workspace(report)); !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("a channel's owner created one: %v", err)
	}
	created, err := w.s.Create(w.as(w.admin), w.workspace(report))
	if err != nil {
		t.Fatal(err)
	}
	if created.OwnerID != (uuid.UUID{}) || created.ChannelID != (uuid.UUID{}) || created.LabelID != w.customer ||
		created.AccountID != w.account || !created.Manageable {
		t.Errorf("created: %+v", created)
	}
	versions, _, err := w.s.Versions(w.as(w.admin), created.ID, 0, 10)
	if err != nil || len(versions) != 1 || versions[0].CreatedBy != w.admin {
		t.Errorf("versions: %+v %v", versions, err)
	}
	ev := w.store.Events()
	if len(ev) != 1 || ev[0].ChannelID != (uuid.UUID{}) || !sameIDs(ev[0].Labeled, []uuid.UUID{w.channel, w.other}) {
		t.Errorf("events: %+v", ev)
	}
	if !slices.Contains(w.audit.actions(), audit.WorkflowCreated) {
		t.Errorf("audit: %v", w.audit.actions())
	}
}

// An admin's key limited to channels uses no admin right beyond them
// (ADR 0009, identity.Principal.ActsAsAdmin): it neither reads nor
// writes a workspace workflow, which runs wherever its label is, nor
// sees it in the overview. In a channel the key reaches it lists the
// workflow there as any reader, managing nothing; a channel it does not
// reach shows it nothing.
func TestAKeyLimitedToChannelsNeverActsOnWorkspaceWorkflows(t *testing.T) {
	w := newWorld(t)
	created, err := w.s.Create(w.as(w.admin), w.workspace(report))
	if err != nil {
		t.Fatal(err)
	}
	limited := identity.WithPrincipal(context.Background(), identity.Principal{
		UserID: w.admin, Role: identity.RoleAdmin, KeyID: uuid.NewV7(), Channels: []uuid.UUID{w.other},
		Scopes: []string{identity.AdminScope("workflow:read"), identity.AdminScope("workflow:write")},
	})
	_, err = w.s.Create(limited, w.workspace(report))
	if !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("create: %v", err)
	}
	_, err = w.s.Get(limited, created.ID)
	if !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("get: %v", err)
	}
	_, err = w.s.Update(limited, created.ID, workflows.Change{Version: 1, Enabled: new(false)})
	if !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("update: %v", err)
	}
	err = w.s.Delete(limited, created.ID)
	if !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("delete: %v", err)
	}
	_, _, err = w.s.ListAll(limited, "", 10)
	if !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("overview: %v", err)
	}
	listed, err := w.s.List(limited, w.other)
	if err != nil || len(listed) != 1 || listed[0].Manageable {
		t.Errorf("in a channel it reaches: %+v %v", listed, err)
	}
	_, _, _, err = w.s.AccessIn(limited, created.ID, w.channel)
	if !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("its runs in a channel it does not reach: %v", err)
	}
	_, _, manages, err := w.s.AccessIn(limited, created.ID, w.other)
	if err != nil || manages {
		t.Errorf("its runs in a channel it reaches: %v %v", manages, err)
	}
}

// A workspace workflow is checked against the workspace's policy: the
// channel a request names, which it must not, tells nothing of that
// channel's limits, here one the caller does not read.
func TestAWorkspaceRequestShowsTheWorkspacesPolicyAlone(t *testing.T) {
	w := newWorld(t)
	read, err := w.s.ChannelLimits(w.as(w.admin), w.other)
	if err != nil {
		t.Fatal(err)
	}
	in := workflows.ChannelLimits{ChannelID: w.other, Version: read.Version, Values: workflows.ChannelValues{RunsPerHour: new(7)}}
	_, err = w.s.SetChannelLimits(w.as(w.admin), in)
	if err != nil {
		t.Fatal(err)
	}
	r := w.workspace(report)
	r.ChannelID = w.other
	got, err := w.s.Validate(w.as(w.admin), r)
	if err != nil {
		t.Fatal(err)
	}
	if got.Allowed.Limits.RunsPerHour == 7 {
		t.Errorf("a channel's limits: %+v", got.Allowed.Limits)
	}
}

// A channel's owners see a workspace workflow's runs in their channel;
// managing them (cancel, retry, start-time data) stays with the admins
// (docs/explanation/workflows.md, "A label as a place").
func TestOwnersSeeAWorkspaceWorkflowsRunsAndAdminsManageThem(t *testing.T) {
	w := newWorld(t)
	created, err := w.s.Create(w.as(w.admin), w.workspace(report))
	if err != nil {
		t.Fatal(err)
	}
	_, _, manages, err := w.s.AccessIn(w.as(w.owner), created.ID, w.channel)
	if err != nil || manages {
		t.Errorf("the channel's owner: manages %v, %v", manages, err)
	}
	_, _, manages, err = w.s.AccessIn(w.as(w.admin), created.ID, w.channel)
	if err != nil || !manages {
		t.Errorf("an admin: manages %v, %v", manages, err)
	}
}

// Once a channel loses the label, its open runs finish (ADR 0037): they
// stay readable by the channel's people and managed by the admins, by the
// run's own channel, while no new run starts there.
func TestARunsChannelAuthorisesItAfterTheLabelCameOff(t *testing.T) {
	w := newWorld(t)
	created, err := w.s.Create(w.as(w.admin), w.workspace(report))
	if err != nil {
		t.Fatal(err)
	}
	delete(w.labeled, w.channel)
	_, _, _, err = w.s.AccessIn(w.as(w.admin), created.ID, w.channel)
	if !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("a new run in a channel without the label: %v", err)
	}
	// Neither brought there nor ever run there: nothing to reach.
	if _, _, _, err := w.s.AccessRuns(w.as(w.admin), created.ID, w.channel); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("the runs of a channel it never ran in: %v", err)
	}
	run := workflows.Run{
		ID: uuid.NewV7(), WorkflowID: created.ID, Version: 1, ChannelID: w.channel, State: workflows.RunRunning,
		Trigger: "schedule", TriggerKey: "schedule:" + uuid.NewV7().String(),
	}
	if _, _, err := w.store.InsertRun(context.Background(), run, workflows.RunLimits{PerHour: 10, AtOnce: 10}); err != nil {
		t.Fatal(err)
	}
	got, _, manages, err := w.s.AccessRuns(w.as(w.admin), created.ID, w.channel)
	if err != nil || !manages || got.ChannelID != w.channel {
		t.Errorf("an admin, the run's channel: %+v manages %v, %v", got, manages, err)
	}
	_, _, manages, err = w.s.AccessRuns(w.as(w.member), created.ID, w.channel)
	if err != nil || manages {
		t.Errorf("a member, the run's channel: manages %v, %v", manages, err)
	}
	_, _, _, err = w.s.AccessRuns(w.as(w.bot), created.ID, w.channel)
	if !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("no member: %v", err)
	}
}

// The admins' overview lists every workspace workflow at once, each with
// the channels it paused in, apart from the channels' workflows, which it
// pages through.
func TestTheOverviewListsWorkspaceWorkflowsApartWithTheirPauses(t *testing.T) {
	w := newWorld(t)
	one, err := w.s.Create(w.as(w.admin), w.workspace(report))
	if err != nil {
		t.Fatal(err)
	}
	r := w.workspace(report)
	r.Name = "Another"
	two, err := w.s.Create(w.as(w.admin), r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.Create(w.as(w.owner), w.request(w.welcome())); err != nil {
		t.Fatal(err)
	}
	for _, c := range []uuid.UUID{w.channel, w.other} {
		if err := w.s.Pause(context.Background(), one.InChannel(c), workflows.ErrorAgentLimit, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	// A pause in a channel the admin does not read counts, but is not
	// listed, as the overview keeps chat's privacy.
	if _, err := w.store.PauseIn(context.Background(), one.ID, uuid.NewV7(), workflows.PauseFailures, time.Now(), workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	// A page at a time, as the channels' workflows.
	first, next, err := w.s.ListWorkspace(w.as(w.admin), "", 1)
	if err != nil || next == "" || len(first) != 1 || first[0].ID != one.ID || first[0].PausedChannels != 3 || !first[0].Manageable {
		t.Fatalf("the first page: %+v %q %v", first, next, err)
	}
	pausedIn := []uuid.UUID{}
	for _, p := range first[0].Pauses {
		pausedIn = append(pausedIn, p.ChannelID)
	}
	if !sameIDs(pausedIn, []uuid.UUID{w.channel, w.other}) || first[0].Pauses[0].Reason != workflows.ErrorAgentLimit {
		t.Errorf("pauses: %+v", first[0].Pauses)
	}
	rest, last, err := w.s.ListWorkspace(w.as(w.admin), next, 1)
	if err != nil || len(rest) != 1 || rest[0].ID != two.ID || rest[0].PausedChannels != 0 {
		t.Errorf("the page after: %+v %q %v", rest, last, err)
	}
	channels, next, err := w.s.ListChannels(w.as(w.admin), "", 10)
	if err != nil || next != "" || len(channels) != 1 || channels[0].Workspace() {
		t.Errorf("channels' workflows: %+v %q %v", channels, next, err)
	}
	if _, _, err := w.s.ListWorkspace(w.as(w.owner), "", 10); !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("an owner: %v", err)
	}
}

// Only admins check a workspace workflow, as only they write one: a
// member and an admin's key limited to channels are refused.
func TestOnlyAdminsValidateAWorkspaceWorkflow(t *testing.T) {
	w := newWorld(t)
	limited := identity.WithPrincipal(context.Background(), identity.Principal{
		UserID: w.admin, Role: identity.RoleAdmin, KeyID: uuid.NewV7(), Channels: []uuid.UUID{w.other},
		Scopes: []string{identity.AdminScope("workflow:read"), identity.AdminScope("workflow:write")},
	})
	for name, ctx := range map[string]context.Context{"a member": w.as(w.member), "a limited key": limited} {
		_, err := w.s.Validate(ctx, w.workspace(report))
		if !errors.Is(err, workflows.ErrForbidden) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func sameIDs(a, b []uuid.UUID) bool {
	return len(a) == len(b) && !slices.ContainsFunc(a, func(id uuid.UUID) bool { return !slices.Contains(b, id) })
}

// A workspace workflow acts in the channel of each run: it names no place,
// and its label must exist; a channel's workflow takes no label.
func TestAWorkspaceWorkflowNamesNoPlaceButALabel(t *testing.T) {
	w := newWorld(t)
	cases := map[string]struct {
		r    workflows.Request
		path string
	}{
		"a place": {w.workspace(`{"trigger":{"kind":"member"},"steps":[{"id":"a","kind":"post","place":"` +
			w.channel.String() + `","text":"Hi"}]}`), "/definition/steps/0/place"},
		"no such label": {func() workflows.Request { r := w.workspace(report); r.LabelID = uuid.NewV7(); return r }(), "/labelId"},
		"a channel too": {func() workflows.Request { r := w.workspace(report); r.ChannelID = w.channel; return r }(), "/channelId"},
		"a channel's workflow with a label": {func() workflows.Request {
			r := w.request(w.welcome())
			r.LabelID = w.customer
			return r
		}(), "/labelId"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := w.s.Validate(w.as(w.admin), c.r)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.ContainsFunc(got.Problems, func(p workflows.Problem) bool { return p.Path == c.path }) {
				t.Errorf("problems: %+v, want one at %s", got.Problems, c.path)
			}
		})
	}
	got, err := w.s.Validate(w.as(w.admin), w.workspace(`{"trigger":{"kind":"member"},"steps":[
	  {"id":"hi","kind":"agent","agentId":"`+w.bot.String()+`","instruction":"Welcome.","thread":"none"}]}`))
	if err != nil || len(got.Problems) != 0 || len(got.Places) != 0 {
		t.Fatalf("valid: %+v %v", got, err)
	}
	if len(got.Payers) != 1 || got.Payers[0].LabelID != w.customer || got.Payers[0].ChannelID != (uuid.UUID{}) {
		t.Errorf("payers: %+v", got.Payers)
	}
}

// A channel's list shows the workspace workflows its labels bring, as
// they stand there; only admins manage them, and only through the label
// does a member see one.
func TestAChannelListsTheWorkspaceWorkflowsItsLabelsBring(t *testing.T) {
	w := newWorld(t)
	created, err := w.s.Create(w.as(w.admin), w.workspace(report))
	if err != nil {
		t.Fatal(err)
	}
	list, err := w.s.List(w.as(w.member), w.channel)
	if err != nil || len(list) != 1 || list[0].ID != created.ID || list[0].LabelID != w.customer ||
		list[0].ChannelID != w.channel || list[0].Manageable {
		t.Errorf("a member's list: %+v %v", list, err)
	}
	list, err = w.s.List(w.as(w.owner), w.sealed)
	if err != nil || len(list) != 0 {
		t.Errorf("an encrypted channel is never a place: %+v %v", list, err)
	}
	if _, err := w.s.Get(w.as(w.member), created.ID); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("a member read it by its id: %v", err)
	}
	if _, err := w.s.Update(w.as(w.owner), created.ID, workflows.Change{Version: 1, Enabled: new(false)}); err == nil {
		t.Error("a channel's owner disabled it")
	}
	list, err = w.s.List(w.as(w.admin), w.channel)
	if err != nil || len(list) != 1 || !list[0].Manageable {
		t.Errorf("an admin's list: %+v %v", list, err)
	}
	all, _, err := w.s.ListAll(w.as(w.admin), "", 10)
	if err != nil || len(all) != 1 || all[0].ID != created.ID || !all[0].Manageable {
		t.Errorf("the admins' overview: %+v %v", all, err)
	}
}

// A billing refusal pauses a workspace workflow in that channel only;
// a disabled account pauses it everywhere. Enabling it resumes it in
// every channel.
func TestAWorkspaceWorkflowPausesInOneChannel(t *testing.T) {
	w := newWorld(t)
	created, err := w.s.Create(w.as(w.admin), w.workspace(report))
	if err != nil {
		t.Fatal(err)
	}
	if err := w.s.Pause(context.Background(), created.InChannel(w.channel), workflows.ErrorAgentLimit, time.Now()); err != nil {
		t.Fatal(err)
	}
	here, _ := w.s.List(w.as(w.member), w.channel)
	there, _ := w.s.List(w.as(w.owner), w.other)
	if len(here) != 1 || here[0].Enabled || here[0].PausedReason != workflows.ErrorAgentLimit {
		t.Errorf("paused here: %+v", here)
	}
	if len(there) != 1 || !there[0].Enabled {
		t.Errorf("there: %+v", there)
	}
	got, err := w.s.Get(w.as(w.admin), created.ID)
	if err != nil || !got.Enabled {
		t.Fatalf("the workflow: %+v %v", got, err)
	}
	if _, err := w.s.Update(w.as(w.admin), created.ID, workflows.Change{Version: 1, Enabled: new(true)}); err != nil {
		t.Fatal(err)
	}
	if here, _ := w.s.List(w.as(w.member), w.channel); len(here) != 1 || !here[0].Enabled {
		t.Errorf("resumed: %+v", here)
	}
	if err := w.s.Pause(context.Background(), created.InChannel(w.other), workflows.ErrorAccountLost, time.Now()); err != nil {
		t.Fatal(err)
	}
	got, err = w.s.Get(w.as(w.admin), created.ID)
	if err != nil || got.Enabled || got.PausedReason != workflows.ErrorAccountLost || got.ChannelID != (uuid.UUID{}) {
		t.Errorf("a disabled account pauses it everywhere: %+v %v", got, err)
	}
}

func TestAnAdminDeletesAWorkspaceWorkflow(t *testing.T) {
	w := newWorld(t)
	created, err := w.s.Create(w.as(w.admin), w.workspace(report))
	if err != nil {
		t.Fatal(err)
	}
	if err := w.s.Delete(w.as(w.owner), created.ID); err == nil {
		t.Error("a channel's owner deleted it")
	}
	if err := w.s.Delete(w.as(w.admin), created.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := w.s.List(w.as(w.member), w.channel); len(list) != 0 {
		t.Errorf("after the delete: %+v", list)
	}
}

// An admin resumes a workspace workflow in one channel it paused in alone:
// it runs there again, its other pauses stay, the channel's screens and
// the overview hear of it, and it is audited with the channel. Resuming
// where it is not paused changes nothing.
func TestAnAdminResumesAWorkspaceWorkflowInOneChannel(t *testing.T) {
	w := newWorld(t)
	wf, err := w.s.Create(w.as(w.admin), w.workspace(report))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []uuid.UUID{w.channel, w.other} {
		if err := w.s.Pause(context.Background(), wf.InChannel(c), workflows.ErrorAgentLimit, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	before := len(w.store.Events())
	got, err := w.s.ResumeIn(w.as(w.admin), wf.ID, w.channel)
	if err != nil || got.ChannelID != w.channel || !got.Enabled || !got.Manageable || len(got.Pauses) != 0 {
		t.Fatalf("resumed: %+v %v", got, err)
	}
	here, _ := w.store.PausedIn(context.Background(), wf.ID, w.channel)
	there, _ := w.store.PausedIn(context.Background(), wf.ID, w.other)
	if here || !there {
		t.Errorf("paused here %v, there %v", here, there)
	}
	events := w.store.Events()[before:]
	if len(events) != 1 || events[0].ChannelID != w.channel || events[0].WorkflowID != wf.ID {
		t.Errorf("events: %+v", events)
	}
	e := w.audit.last()
	if e.Action != audit.WorkflowEnabled || e.Actor != w.admin || e.Details["channelId"] != w.channel.String() {
		t.Errorf("audit: %+v", e)
	}
	_, err = w.s.ResumeIn(w.as(w.admin), wf.ID, w.channel)
	if err != nil || len(w.store.Events()) != before+1 || w.audit.count(audit.WorkflowEnabled) != 1 {
		t.Errorf("again: %v, %d events, %d audited", err, len(w.store.Events())-before, w.audit.count(audit.WorkflowEnabled))
	}
}

// Only an admin resumes a workspace workflow, in a channel they read; a
// channel's workflow pauses as a whole and is enabled instead, and one
// whose account an admin disabled stays paused.
func TestResumingInOneChannelIsTheAdminsAndAWorkspaceWorkflows(t *testing.T) {
	w := newWorld(t)
	wf, err := w.s.Create(w.as(w.admin), w.workspace(report))
	if err != nil {
		t.Fatal(err)
	}
	if err := w.s.Pause(context.Background(), wf.InChannel(w.channel), workflows.PauseFailures, time.Now()); err != nil {
		t.Fatal(err)
	}
	_, err = w.s.ResumeIn(w.as(w.owner), wf.ID, w.channel)
	if !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("a channel's owner: %v", err)
	}
	_, err = w.s.ResumeIn(w.as(w.admin), wf.ID, uuid.NewV7())
	if !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("a channel the admin does not read: %v", err)
	}
	own, err := w.s.Create(w.as(w.owner), w.request(w.welcome()))
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.s.ResumeIn(w.as(w.admin), own.ID, w.channel)
	if !errors.Is(err, workflows.ErrConflict) {
		t.Errorf("a channel's workflow: %v", err)
	}
	// The service's accounts share the list of active ones: the account is
	// disabled for it too.
	w.accounts.active[slices.Index(w.accounts.active, w.account)] = uuid.UUID{}
	_, err = w.s.ResumeIn(w.as(w.admin), wf.ID, w.channel)
	paused, _ := w.store.PausedIn(context.Background(), wf.ID, w.channel)
	if !errors.Is(err, workflows.ErrConflict) || !paused {
		t.Errorf("a disabled account: %v, paused %v", err, paused)
	}
}

// A command that works in every channel is a workspace workflow's, which
// then needs no label; a channel's workflow may not have one.
func TestACommandEverywhereIsAWorkspaceWorkflowsWithoutALabel(t *testing.T) {
	w := newWorld(t)
	const def = `{"trigger":{"kind":"command","command":"ticket","everywhere":true},"steps":[
	  {"id":"a","kind":"post","text":"Noted: {{trigger.text}}","answer":true}]}`
	r := w.workspace(def)
	r.LabelID = uuid.UUID{}
	got, err := w.s.Validate(w.as(w.admin), r)
	if err != nil || len(got.Problems) != 0 {
		t.Fatalf("a workspace workflow without a label: %+v %v", got.Problems, err)
	}
	channels := w.request(w.welcome())
	channels.Definition = []byte(def)
	got, err = w.s.Validate(w.as(w.owner), channels)
	if err != nil || !slices.ContainsFunc(got.Problems, func(p workflows.Problem) bool { return p.Path == "/definition/trigger/everywhere" }) {
		t.Errorf("a channel's workflow: %+v %v", got.Problems, err)
	}
}
