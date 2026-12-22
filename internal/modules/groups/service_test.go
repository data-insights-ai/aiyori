// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package groups_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/groups"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/groupstest"
)

// workspace is the rule of who creates groups.
type workspace struct{ who identity.Who }

func (w *workspace) Workspace(context.Context) (identity.Workspace, error) {
	return identity.Workspace{GroupCreation: w.who}, nil
}

type harness struct {
	t         *testing.T
	store     *groupstest.Store
	people    *groupstest.People
	workspace *workspace
	audit     *audittest.Recorder
	now       time.Time
	service   *groups.Service
}

func newHarness(t *testing.T) *harness {
	h := &harness{t: t, store: groupstest.NewStore(), people: &groupstest.People{}, workspace: &workspace{who: identity.WhoAdmins},
		audit: &audittest.Recorder{}, now: time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)}
	h.service = groups.NewService(groups.Ports{Store: h.store, People: h.people, Workspace: h.workspace, Audit: h.audit, Now: func() time.Time { return h.now }})
	return h
}

// person is an enabled person in a browser session.
func (h *harness) person(role identity.Role) (context.Context, uuid.UUID) {
	id := uuid.NewV7()
	h.people.Enable(id)
	return identity.WithPrincipal(context.Background(), identity.Principal{UserID: id, Role: role, SessionID: uuid.NewV7()}), id
}

func (h *harness) admin() (context.Context, uuid.UUID)  { return h.person(identity.RoleAdmin) }
func (h *harness) member() (context.Context, uuid.UUID) { return h.person(identity.RoleMember) }

func (h *harness) last() audit.Entry {
	h.t.Helper()
	entries := h.audit.Entries()
	if len(entries) == 0 {
		h.t.Fatal("nothing audited")
	}
	return entries[len(entries)-1]
}

func TestOnlyAdminsCreateGroupsUntilTheWorkspaceLetsEveryone(t *testing.T) {
	h := newHarness(t)
	bob, bobID := h.member()
	if _, err := h.service.Create(bob, groups.New{Handle: "backend", DisplayName: "Backend"}); !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("a member under the default rule: %v", err)
	}
	h.workspace.who = identity.WhoEveryone
	g, err := h.service.Create(bob, groups.New{Handle: " @Backend ", DisplayName: " Backend team ", Members: []uuid.UUID{bobID, bobID}})
	if err != nil {
		t.Fatal(err)
	}
	if g.Handle != "backend" || g.DisplayName != "Backend team" || g.CreatedBy != bobID || !slices.Equal(g.Members, []uuid.UUID{bobID}) {
		t.Errorf("group %+v", g)
	}
	if e := h.last(); e.Action != audit.GroupCreated || e.Target != "groups/"+g.ID.String() {
		t.Errorf("audit %+v", e)
	}
}

func TestAGroupHandleIsUniqueLowerCaseAndNoBroadcast(t *testing.T) {
	h := newHarness(t)
	admin, _ := h.admin()
	if _, err := h.service.Create(admin, groups.New{Handle: "backend", DisplayName: "Backend"}); err != nil {
		t.Fatal(err)
	}
	for handle, want := range map[string]error{
		"BACKEND": identity.ErrConflict, "channel": identity.ErrInvalidInput, "@here": identity.ErrInvalidInput,
		"everyone": identity.ErrInvalidInput, "-dash": identity.ErrInvalidInput, "has space": identity.ErrInvalidInput,
		"": identity.ErrInvalidInput, "a234567890123456789012345678901234567890x": identity.ErrInvalidInput,
	} {
		if _, err := h.service.Create(admin, groups.New{Handle: handle, DisplayName: "X"}); !errors.Is(err, want) {
			t.Errorf("%q: %v, want %v", handle, err, want)
		}
	}
}

func TestGroupsHoldEnabledPeopleOnly(t *testing.T) {
	h := newHarness(t)
	admin, adminID := h.admin()
	_, bobID := h.member()
	_, err := h.service.Create(admin, groups.New{Handle: "ops", DisplayName: "Ops", Members: []uuid.UUID{uuid.NewV7()}})
	if !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("no enabled person as member: %v", err)
	}
	g, err := h.service.Create(admin, groups.New{Handle: "ops", DisplayName: "Ops", Members: []uuid.UUID{bobID, adminID}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.AddMember(admin, g.ID, uuid.NewV7()); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("an unknown account: %v", err)
	}
	h.people.Disable(bobID)
	members, err := h.service.GroupMembers(context.Background(), []uuid.UUID{g.ID, uuid.NewV7()})
	if err != nil || len(members) != 1 || !slices.Equal(members[g.ID], []uuid.UUID{adminID}) {
		t.Errorf("members after disabling Bob: %v, %v", members, err)
	}
	h.people.Enable(bobID)
	if got, _ := h.service.Group(admin, g.ID); len(got.Members) != 2 || !slices.Contains(got.Members, bobID) {
		t.Errorf("members after enabling Bob: %v", got.Members)
	}
	if names, err := h.service.GroupNames(context.Background(), []uuid.UUID{g.ID, uuid.NewV7()}); err != nil || len(names) != 1 || names[g.ID] != "Ops" {
		t.Errorf("names %v, %v", names, err)
	}
}

func TestTheCreatorAndAdminsChangeAGroupAndMembersMayLeave(t *testing.T) {
	h := newHarness(t)
	admin, _ := h.admin()
	h.workspace.who = identity.WhoEveryone
	bob, bobID := h.member()
	carla, carlaID := h.member()
	g, err := h.service.Create(bob, groups.New{Handle: "web", DisplayName: "Web", Members: []uuid.UUID{carlaID}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.Update(carla, g.ID, groups.Change{DisplayName: new("Mine")}); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a member renames: %v", err)
	}
	if _, err := h.service.AddMember(carla, g.ID, carlaID); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a member adds: %v", err)
	}
	h.now = h.now.Add(time.Minute)
	if got, err := h.service.Update(admin, g.ID, groups.Change{Handle: new("frontend")}); err != nil || got.Handle != "frontend" || !got.UpdatedAt.Equal(h.now) {
		t.Errorf("an admin renames: %+v, %v", got, err)
	}
	if got, err := h.service.AddMember(bob, g.ID, bobID); err != nil || len(got.Members) != 2 {
		t.Errorf("the creator adds: %+v, %v", got, err)
	}
	if e := h.last(); e.Action != audit.GroupMemberAdded || e.Target != "groups/"+g.ID.String() || e.Details["user"] != bobID.String() {
		t.Errorf("audit %+v", e)
	}
	if got, err := h.service.RemoveMember(carla, g.ID, carlaID); err != nil || !slices.Equal(got.Members, []uuid.UUID{bobID}) {
		t.Errorf("a member leaves: %+v, %v", got, err)
	}
	if err := h.service.Delete(carla, g.ID); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a former member deletes: %v", err)
	}
	if err := h.service.Delete(bob, g.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.Group(bob, g.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("after delete: %v", err)
	}
	if e := h.last(); e.Action != audit.GroupDeleted || len(e.Details) != 0 {
		t.Errorf("audit %+v", e)
	}
}

func TestEveryGroupChangeTellsTheDirectory(t *testing.T) {
	h := newHarness(t)
	admin, _ := h.admin()
	g, err := h.service.Create(admin, groups.New{Handle: "qa", DisplayName: "QA"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.Update(admin, g.ID, groups.Change{DisplayName: new("QA")}); err != nil {
		t.Fatal(err)
	}
	if events := h.store.Events(); !slices.Equal(events, []uuid.UUID{g.ID}) {
		t.Fatalf("events %v (an unchanged name tells nobody)", events)
	}
}

func TestAKeyLimitedToChannelsReadsGroupsButManagesNone(t *testing.T) {
	h := newHarness(t)
	admin, adminID := h.admin()
	g, err := h.service.Create(admin, groups.New{Handle: "qa", DisplayName: "QA"})
	if err != nil {
		t.Fatal(err)
	}
	limited := identity.WithPrincipal(context.Background(), identity.Principal{
		UserID: adminID, Role: identity.RoleAdmin, KeyID: uuid.NewV7(), Scopes: []string{identity.ScopeIdentityAdminWrite}, Channels: []uuid.UUID{uuid.NewV7()},
	}.ForOperation(identity.ScopeIdentityWrite))
	if all, err := h.service.Groups(limited); err != nil || len(all) != 1 {
		t.Errorf("list: %v, %v", all, err)
	}
	if _, err := h.service.Create(limited, groups.New{Handle: "x", DisplayName: "X"}); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("create: %v", err)
	}
	if err := h.service.Delete(limited, g.ID); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("delete: %v", err)
	}
}

// An erased person leaves every group; a demo visitor's own groups go too,
// a person's stay.
func TestAnErasureTakesThePersonOutOfEveryGroup(t *testing.T) {
	h := newHarness(t)
	h.workspace.who = identity.WhoEveryone
	admin, adminID := h.admin()
	visitor, visitorID := h.member()
	kept, err := h.service.Create(admin, groups.New{Handle: "kept", DisplayName: "Kept", Members: []uuid.UUID{adminID, visitorID}})
	if err != nil {
		t.Fatal(err)
	}
	own, err := h.service.Create(visitor, groups.New{Handle: "own", DisplayName: "Own", Members: []uuid.UUID{adminID}})
	if err != nil {
		t.Fatal(err)
	}
	if in, err := h.service.MemberOf(context.Background(), visitorID); err != nil || len(in) != 1 || in[0].ID != kept.ID {
		t.Fatalf("member of %+v, %v", in, err)
	}
	if err := h.service.EraseMember(context.Background(), visitorID, true); err != nil {
		t.Fatal(err)
	}
	if in, _ := h.service.MemberOf(context.Background(), visitorID); len(in) != 0 {
		t.Errorf("after the erasure: %+v", in)
	}
	if _, err := h.service.Group(admin, own.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("the visitor's group: %v", err)
	}
	if g, _ := h.service.Group(admin, kept.ID); !slices.Equal(g.Members, []uuid.UUID{adminID}) {
		t.Errorf("kept %+v", g)
	}
}

// Many groups that share their members resolve each to its enabled
// people, in the order they were added, and identity is asked about each
// account once.
func TestGroupsSharingMembersResolveEachAccountOnce(t *testing.T) {
	h := newHarness(t)
	admin, _ := h.admin()
	people := make([]uuid.UUID, 200)
	for i := range people {
		_, people[i] = h.member()
	}
	h.people.Disable(people[0])
	var ids []uuid.UUID
	for range 50 {
		g, err := h.service.Create(admin, groups.New{Handle: "g" + uuid.NewV7().String()[24:], DisplayName: "G", Members: people[1:]})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, g.ID)
	}
	h.people.Disable(people[1])
	before := len(h.people.Asked())
	members, err := h.service.GroupMembers(context.Background(), ids)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if !slices.Equal(members[id], people[2:]) {
			t.Fatalf("group %s: %d members, want the %d enabled", id, len(members[id]), len(people)-2)
		}
	}
	asked := h.people.Asked()[before:]
	distinct := slices.Compact(slices.SortedFunc(slices.Values(asked), func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) }))
	if len(asked) != len(people)-1 || len(distinct) != len(asked) {
		t.Errorf("identity was asked about %d accounts, want each of the %d members once", len(asked), len(people)-1)
	}
}

// A guest neither reads nor manages groups (docs/explanation/guests.md); identity keeps it
// out of their members (InsidersOf).
func TestGroupsAreClosedToGuests(t *testing.T) {
	h := newHarness(t)
	h.workspace.who = identity.WhoEveryone
	ada, _ := h.admin()
	g, err := h.service.Create(ada, groups.New{Handle: "backend", DisplayName: "Backend"})
	if err != nil {
		t.Fatal(err)
	}
	gus, _ := h.person(identity.RoleGuest)
	if _, err := h.service.Groups(gus); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("list: %v", err)
	}
	if _, err := h.service.Group(gus, g.ID); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("read: %v", err)
	}
	if _, err := h.service.Create(gus, groups.New{Handle: "outside", DisplayName: "Outside"}); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("create: %v", err)
	}
}
