// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package groups_test

import (
	"context"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/groups"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/groupstest"
)

// followed records what chat was told.
type followed struct {
	told      []groupstest.MemberEvent
	forgotten []uuid.UUID
	rechecked []uuid.UUID
	linkers   []uuid.UUID
}

func (f *followed) Recheck(_ context.Context, groupID, _ uuid.UUID) error {
	f.rechecked = append(f.rechecked, groupID)
	return nil
}

func (f *followed) RecheckLinker(_ context.Context, userID, _ uuid.UUID, _ []uuid.UUID) error {
	f.linkers = append(f.linkers, userID)
	return nil
}

func (f *followed) Follow(_ context.Context, groupID, userID uuid.UUID, member bool, _ time.Time) error {
	f.told = append(f.told, groupstest.MemberEvent{Group: groupID, User: userID, Added: member})
	return nil
}

func (f *followed) Sweep(context.Context) (int, error) { return 0, nil }

func (f *followed) LinkedToPrivate(context.Context, uuid.UUID) (bool, error) { return false, nil }

func (f *followed) Forget(_ context.Context, groupID uuid.UUID) error {
	f.forgotten = append(f.forgotten, groupID)
	return nil
}

// Every change of a group's members writes its event, and Follow tells
// chat the membership as it is when heard, not as the event says.
func TestMemberChangesAreEventsThatChannelsFollow(t *testing.T) {
	h := newHarness(t)
	f := &followed{}
	h.service = groups.NewService(groups.Ports{Store: h.store, People: h.people, Workspace: h.workspace, Audit: h.audit, Channels: f,
		Now: func() time.Time { return h.now }})
	admin, adminID := h.admin()
	_, ada := h.member()
	g, err := h.service.Create(admin, groups.New{Handle: "ops", DisplayName: "Ops", Members: []uuid.UUID{ada}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.RemoveMember(admin, g.ID, ada); err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.AddMember(admin, g.ID, adminID); err != nil {
		t.Fatal(err)
	}
	if err := h.service.Delete(admin, g.ID); err != nil {
		t.Fatal(err)
	}
	want := []groupstest.MemberEvent{
		groupstest.Event(g.ID, ada, true), groupstest.Event(g.ID, ada, false),
		groupstest.Event(g.ID, adminID, true), groupstest.Event(g.ID, adminID, false),
	}
	if got := h.store.MemberEvents(); !slices.Equal(got, want) {
		t.Fatalf("events %v, want %v", got, want)
	}

	// The first event heard late: the group is gone, so its links go, and
	// Ada leaves the channels she came to through it.
	if err := h.service.Follow(context.Background(), g.ID, ada); err != nil {
		t.Fatal(err)
	}
	left := groupstest.Event(g.ID, ada, false)
	if !slices.Equal(f.forgotten, []uuid.UUID{g.ID}) || !slices.Equal(f.told, []groupstest.MemberEvent{left}) {
		t.Errorf("told %v, forgot %v", f.told, f.forgotten)
	}
	other, err := h.service.Create(admin, groups.New{Handle: "dev", DisplayName: "Dev", Members: []uuid.UUID{ada}})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.service.Follow(context.Background(), other.ID, ada); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.told, []groupstest.MemberEvent{left, groupstest.Event(other.ID, ada, true)}) {
		t.Errorf("told %v", f.told)
	}
}
