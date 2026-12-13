// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package claims_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/groups"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/claims"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/groupstest"
)

type everyone struct{}

func (everyone) Workspace(context.Context) (identity.Workspace, error) {
	return identity.Workspace{GroupCreation: identity.WhoEveryone}, nil
}

type okta struct{ id uuid.UUID }

func (o okta) ProviderNames(context.Context) (map[uuid.UUID]string, error) {
	return map[uuid.UUID]string{o.id: "Okta"}, nil
}

func (okta) ManagedOf(context.Context, uuid.UUID, []uuid.UUID) ([]uuid.UUID, error) { return nil, nil }

type world struct {
	store    *groupstest.Store
	people   *groupstest.People
	audit    *audittest.Recorder
	service  *groups.Service
	claims   *claims.Service
	provider uuid.UUID
	admin    context.Context
}

func newWorld() *world {
	w := &world{store: groupstest.NewStore(), people: &groupstest.People{}, audit: &audittest.Recorder{}, provider: uuid.NewV7()}
	w.service = groups.NewService(groups.Ports{Store: w.store, People: w.people, Workspace: everyone{}, Audit: w.audit,
		Providers: okta{w.provider}, Now: func() time.Time { return time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC) }})
	w.claims = claims.New(w.service)
	adminID := uuid.NewV7()
	w.people.Enable(adminID)
	w.admin = identity.WithPrincipal(context.Background(), identity.Principal{UserID: adminID, Role: identity.RoleAdmin, SessionID: uuid.NewV7()})
	return w
}

func (w *world) group(t *testing.T, handle, claim string) groups.Group {
	t.Helper()
	g, err := w.service.Create(w.admin, groups.New{Handle: handle, DisplayName: handle})
	if err != nil {
		t.Fatal(err)
	}
	if claim != "" {
		if g, err = w.claims.SetClaim(w.admin, g.ID, &w.provider, claim); err != nil {
			t.Fatal(err)
		}
	}
	return g
}

func (w *world) membersOf(t *testing.T, id uuid.UUID) []uuid.UUID {
	t.Helper()
	g, err := w.service.Group(w.admin, id)
	if err != nil {
		t.Fatal(err)
	}
	return g.Members
}

func TestASignInsClaimSetsTheMarkedGroups(t *testing.T) {
	w := newWorld()
	ops, dev, plain := w.group(t, "ops", "ops-team"), w.group(t, "dev", "dev-team"), w.group(t, "plain", "")
	ada := uuid.NewV7()
	w.people.Enable(ada)
	if ops.Claim != "ops-team" || ops.ManagedByName != "Okta" {
		t.Errorf("marked %+v", ops)
	}
	if err := w.claims.ApplyClaims(context.Background(), w.provider, ada, []string{"ops-team", "dev-team", "plain"}, false); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(w.membersOf(t, ops.ID), ada) || !slices.Contains(w.membersOf(t, dev.ID), ada) || slices.Contains(w.membersOf(t, plain.ID), ada) {
		t.Error("the claim sets only the marked groups")
	}
	if err := w.claims.ApplyClaims(context.Background(), w.provider, ada, []string{"dev-team"}, false); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(w.membersOf(t, ops.ID), ada) {
		t.Error("a group the claim no longer lists lets her go")
	}
	// An overage changes nothing and is audited.
	if err := w.claims.ApplyClaims(context.Background(), w.provider, ada, nil, true); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(w.membersOf(t, dev.ID), ada) {
		t.Error("an overage took her out")
	}
	want := []groupstest.MemberEvent{groupstest.Event(ops.ID, ada, true), groupstest.Event(dev.ID, ada, true), groupstest.Event(ops.ID, ada, false)}
	if got := w.store.MemberEvents(); !slices.ContainsFunc(got, func(e groupstest.MemberEvent) bool { return e == want[2] }) || len(got) != 3 {
		t.Errorf("events %v, want %v in some order", got, want)
	}
	var reasons, overages int
	for _, e := range w.audit.Entries() {
		if e.Details["reason"] == "claim" {
			reasons++
		}
		if e.Action == audit.GroupClaimFailed && e.Details["reason"] == "overage" {
			overages++
		}
	}
	if reasons != 3 || overages != 1 {
		t.Errorf("audited %d changes and %d overages", reasons, overages)
	}
}

func TestAClaimNeverAddsAGuestAndOwnsItsGroup(t *testing.T) {
	w := newWorld()
	ops := w.group(t, "ops", "ops")
	guest := uuid.NewV7() // InsidersOf leaves out a guest, as it leaves out one never enabled
	if err := w.claims.ApplyClaims(context.Background(), w.provider, guest, []string{"ops"}, false); err != nil {
		t.Fatal(err)
	}
	if len(w.membersOf(t, ops.ID)) != 0 {
		t.Error("a guest joined through a claim")
	}
	ada := uuid.NewV7()
	w.people.Enable(ada)
	if _, err := w.service.AddMember(w.admin, ops.ID, ada); !errors.Is(err, identity.ErrConflict) {
		t.Errorf("a change by hand of a claim-managed group: %v", err)
	}
	member := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember, SessionID: uuid.NewV7()})
	if _, err := w.claims.SetClaim(member, ops.ID, nil, ""); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a member clears a claim: %v", err)
	}
	if _, err := w.claims.SetClaim(w.admin, ops.ID, new(uuid.NewV7()), "x"); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("an unknown provider: %v", err)
	}
	other := w.group(t, "other", "")
	if _, err := w.claims.SetClaim(w.admin, other.ID, &w.provider, "ops"); !errors.Is(err, identity.ErrConflict) {
		t.Errorf("a claim another group has: %v", err)
	}
	g, err := w.claims.SetClaim(w.admin, ops.ID, nil, "")
	if err != nil || g.ClaimProvider != nil || g.Claim != "" {
		t.Fatalf("%+v, %v", g, err)
	}
	if _, err := w.service.AddMember(w.admin, ops.ID, ada); err != nil {
		t.Errorf("a cleared group changes by hand again: %v", err)
	}
}
