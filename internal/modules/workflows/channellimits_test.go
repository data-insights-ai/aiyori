// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

// problemAt reports whether err is Invalid with a problem at path.
func problemAt(err error, path string) bool {
	var invalid *workflows.Invalid
	if !errors.As(err, &invalid) {
		return false
	}
	for _, p := range invalid.Problems {
		if p.Path == path {
			return true
		}
	}
	return false
}

// A channel's owners set each limit within, and at, the workspace's; one
// above it, a shortest interval below it or a retention longer than the
// workspace's for workflows is refused at its field.
func TestAChannelsLimitsStayWithinTheWorkspaces(t *testing.T) {
	w := newWorld(t)
	w.setPolicy(t, func(p *workflows.Policy) { p.RetentionDays = 30 })
	for _, c := range []struct {
		name string
		in   workflows.ChannelLimits
		path string
	}{
		{"within", workflows.ChannelLimits{Values: workflows.ChannelValues{RunsPerHour: new(60), MinIntervalMinutes: new(10)}, RetentionDays: 7}, ""},
		{"at", workflows.ChannelLimits{Values: workflows.ChannelValues{RunsPerHour: new(120), MinIntervalMinutes: new(5), RunDepth: new(3)}, RetentionDays: 30}, ""},
		{"a limit above", workflows.ChannelLimits{Values: workflows.ChannelValues{RunsPerHour: new(121)}}, "/limits/runsPerHour"},
		{"an interval below", workflows.ChannelLimits{Values: workflows.ChannelValues{MinIntervalMinutes: new(4)}}, "/limits/minIntervalMinutes"},
		{"a longer retention", workflows.ChannelLimits{RetentionDays: 31}, "/retentionDays"},
	} {
		read, err := w.s.ChannelLimits(w.as(w.owner), w.channel)
		if err != nil {
			t.Fatal(err)
		}
		c.in.ChannelID, c.in.Version = w.channel, read.Version
		got, err := w.s.SetChannelLimits(w.as(w.owner), c.in)
		switch {
		case c.path == "" && err != nil:
			t.Errorf("%s: %v", c.name, err)
		case c.path == "" && (got.Version != read.Version+1 || got.Effective.RunsPerHour != *c.in.Values.RunsPerHour):
			t.Errorf("%s: %+v", c.name, got)
		case c.path != "" && !problemAt(err, c.path):
			t.Errorf("%s: %v; want a problem at %s", c.name, err, c.path)
		}
	}
}

// Members read the channel's limits and may not change them; an owner's
// change names the version it read, is audited with the key used and
// sends the channel's event with no workflow.
func TestAChannelsOwnersSetItsLimitsMembersReadThem(t *testing.T) {
	w := newWorld(t)
	read, err := w.s.ChannelLimits(w.as(w.member), w.channel)
	if err != nil || read.Manageable || read.Version != 0 || read.Effective != workflows.DefaultLimits || read.Workspace != workflows.DefaultLimits {
		t.Fatalf("a member read %+v, %v", read, err)
	}
	in := workflows.ChannelLimits{ChannelID: w.channel, Values: workflows.ChannelValues{RunsAtOnce: new(2)}}
	_, err = w.s.SetChannelLimits(w.as(w.member), in)
	if !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("a member set them: %v", err)
	}
	keyID := uuid.NewV7()
	owner := identity.WithPrincipal(context.Background(), identity.Principal{UserID: w.owner, Role: identity.RoleMember, KeyID: keyID})
	set, err := w.s.SetChannelLimits(owner, in)
	if err != nil || set.Version != 1 || set.UpdatedBy != w.owner || !set.Manageable || set.Effective.RunsAtOnce != 2 {
		t.Fatalf("the owner set %+v, %v", set, err)
	}
	_, err = w.s.SetChannelLimits(owner, in)
	if !errors.Is(err, workflows.ErrConflict) {
		t.Errorf("from a version no longer stored: %v", err)
	}
	var entry audit.Entry
	for _, e := range w.audit.entries {
		if e.Action == audit.WorkflowLimitsUpdated {
			entry = e
		}
	}
	if entry.Actor != w.owner || entry.KeyID != keyID || entry.Target != "channels/"+w.channel.String() || entry.Details["runsAtOnce"] != "2" {
		t.Errorf("audited %+v", entry)
	}
	evs := w.store.Events()
	if last := evs[len(evs)-1]; last.ChannelID != w.channel || last.WorkflowID != (uuid.UUID{}) {
		t.Errorf("event %+v", last)
	}
}

// An archived channel is read-only: its owner reads its limits as not
// manageable, and a change is refused as chat's archived conflict.
func TestAnArchivedChannelsLimitsAreReadOnly(t *testing.T) {
	owner, channel, at := uuid.NewV7(), uuid.NewV7(), time.Now()
	archived := chat.ChannelView{Role: chat.RoleOwner, ArchivedAt: &at}
	s := workflows.NewService(workflows.Ports{
		Store: &workflowstest.Store{}, Chat: chats{{channel, owner}: archived}, Audit: &auditLog{},
	})
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{UserID: owner, Role: identity.RoleMember})
	read, err := s.ChannelLimits(ctx, channel)
	if err != nil || read.Manageable {
		t.Errorf("read %+v, %v; want not manageable", read, err)
	}
	_, err = s.SetChannelLimits(ctx, workflows.ChannelLimits{ChannelID: channel, Values: workflows.ChannelValues{RunsPerHour: new(1)}})
	if !errors.Is(err, workflows.ErrConflict) || !errors.Is(err, chat.ErrArchived) {
		t.Errorf("set: %v; want the channel's archived conflict", err)
	}
}

// A channel's own workflows per channel hold for a new workflow, and
// validateWorkflow gives the channel's limits.
func TestTheChannelsWorkflowsPerChannelHold(t *testing.T) {
	w := newWorld(t)
	_, err := w.s.SetChannelLimits(w.as(w.owner), workflows.ChannelLimits{
		ChannelID: w.channel, Values: workflows.ChannelValues{WorkflowsPerChannel: new(1), StepsPerDefinition: new(1)},
	})
	if err != nil {
		t.Fatal(err)
	}
	v, err := w.s.Validate(w.as(w.owner), w.request(w.welcome()))
	if err != nil || v.Allowed.Limits.WorkflowsPerChannel != 1 || !problemAt(&workflows.Invalid{Problems: v.Problems}, "/definition/steps") {
		t.Errorf("validated %+v, %v; want the channel's limits", v, err)
	}
	one := `{"trigger":{"kind":"member"},"steps":[{"id":"tell","kind":"post","place":"` + w.other.String() + `","text":"hi"}]}`
	_, err = w.s.Create(w.as(w.owner), w.request(one))
	if err != nil {
		t.Fatal(err)
	}
	second := w.request(one)
	second.Name = "Second"
	_, err = w.s.Create(w.as(w.owner), second)
	if !errors.Is(err, workflows.ErrConflict) {
		t.Errorf("a second workflow: %v; want a conflict", err)
	}
}

// A workspace value lowered below the channel's applies to the channel
// at once; one raised leaves the channel's.
func TestAWorkspaceValueLoweredBelowAChannelsAppliesAtOnce(t *testing.T) {
	w := newWorld(t)
	_, err := w.s.SetChannelLimits(w.as(w.owner), workflows.ChannelLimits{ChannelID: w.channel, Values: workflows.ChannelValues{RunsPerHour: new(100)}})
	if err != nil {
		t.Fatal(err)
	}
	w.setPolicy(t, func(p *workflows.Policy) { p.Limits.RunsPerHour = 50 })
	got, err := w.s.ForChannel(context.Background(), w.channel)
	if err != nil || got.Limits.RunsPerHour != 50 {
		t.Errorf("lowered: %d, %v; want 50", got.Limits.RunsPerHour, err)
	}
	w.setPolicy(t, func(p *workflows.Policy) { p.Limits.RunsPerHour = 500 })
	got, err = w.s.ForChannel(context.Background(), w.channel)
	if err != nil || got.Limits.RunsPerHour != 100 {
		t.Errorf("raised: %d, %v; want the channel's 100", got.Limits.RunsPerHour, err)
	}
}
