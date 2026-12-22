// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package groupstest

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/groups"
)

// Rows makes the rows of identity's schema a group's rows reference: an
// account (a creator, a member) and a sign-on provider (SCIM's, a
// claim's). The fake's are fresh ids.
type Rows struct{ Account, Provider func() uuid.UUID }

// StoreContract is what every groups.Store holds: this package's fake in
// its unit test and the postgres store in its integration test, so the
// fake cannot drift from the real store. open returns an empty store and
// the maker of the rows it references.
func StoreContract(t *testing.T, open func(t *testing.T) (groups.Store, Rows)) {
	run := func(name string, check func(*testing.T, groups.Store, Rows)) {
		t.Run(name, func(t *testing.T) {
			s, rows := open(t)
			check(t, s, rows)
		})
	}
	run("a group stored without claim or members, read by id and by handle", stored)
	run("an update changes the handle, name, provider's id and time only", updated)
	run("members in the order they were added, gone with their group", members)
	run("an erasure takes a person out, and a visitor's groups away", erased)
	run("a claim names one group of a provider, never SCIM's", claimed)
	run("a provider's groups by creation, a page and the count of all", managed)
	run("events only in a transaction, which keeps nothing when it fails", transactions)
}

// day is the fixed time of the contract's groups, as the database keeps
// times: microseconds, UTC.
var day = time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)

// newGroup is a plain group of handle by creator, created at.
func newGroup(handle string, creator uuid.UUID, at time.Time) groups.Group {
	return groups.Group{ID: uuid.NewV7(), Handle: handle, DisplayName: "Team " + handle, CreatedBy: creator, CreatedAt: at, UpdatedAt: at}
}

// scim is a group of handle the provider manages as external.
func scim(handle string, creator, provider uuid.UUID, external string, at time.Time) groups.Group {
	g := newGroup(handle, creator, at)
	g.ManagedBy, g.ExternalID = &provider, external
	return g
}

func insert(t *testing.T, s groups.Store, gs ...groups.Group) {
	t.Helper()
	for _, g := range gs {
		if err := s.Insert(t.Context(), g); err != nil {
			t.Fatal(err)
		}
	}
}

func handles(gs []groups.Group) []string {
	out := make([]string, len(gs))
	for i, g := range gs {
		out[i] = g.Handle
	}
	return out
}

// same reports whether got is want as stored: no members, times in UTC.
func same(got, want groups.Group) bool {
	return got.ID == want.ID && got.Handle == want.Handle && got.DisplayName == want.DisplayName && got.CreatedBy == want.CreatedBy &&
		got.CreatedAt.Equal(want.CreatedAt) && got.UpdatedAt.Equal(want.UpdatedAt) && len(got.Members) == 0 &&
		equalID(got.ManagedBy, want.ManagedBy) && got.ExternalID == want.ExternalID && equalID(got.ClaimProvider, want.ClaimProvider) && got.Claim == want.Claim
}

func equalID(a, b *uuid.UUID) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }

func stored(t *testing.T, s groups.Store, rows Rows) {
	ctx := t.Context()
	ada, provider := rows.Account(), rows.Provider()
	web := newGroup("web", ada, day)
	web.Members, web.ClaimProvider, web.Claim = []uuid.UUID{ada}, &provider, "web-team"
	managedOps := scim("ops", ada, provider, "00g1", day)
	insert(t, s, managedOps, web)
	want := web
	want.Members, want.ClaimProvider, want.Claim = nil, nil, ""
	if got, err := s.ByID(ctx, web.ID); err != nil || !same(got, want) {
		t.Errorf("web, without members or a claim: %+v, %v", got, err)
	}
	if got, _ := s.ByID(ctx, managedOps.ID); !same(got, managedOps) {
		t.Errorf("the SCIM group: %+v", got)
	}
	if _, err := s.ByID(ctx, uuid.NewV7()); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("a group of none: %v", err)
	}
	if err := s.Insert(ctx, newGroup("web", ada, day)); !errors.Is(err, identity.ErrConflict) {
		t.Errorf("a taken handle: %v", err)
	}
	if err := s.Insert(ctx, scim("ops2", ada, provider, "00g1", day)); !errors.Is(err, identity.ErrConflict) {
		t.Errorf("a provider's taken id: %v", err)
	}
	same := newGroup("other", ada, day)
	same.ID = web.ID
	if err := s.Insert(ctx, same); err == nil {
		t.Error("a second group of one id was stored")
	}
	insert(t, s, scim("dev", ada, rows.Provider(), "00g1", day), newGroup("api", ada, day))
	if all, err := s.All(ctx); err != nil || !slices.Equal(handles(all), []string{"api", "dev", "ops", "web"}) {
		t.Errorf("all by handle: %v, %v", handles(all), err)
	}
	if found, err := s.ByIDs(ctx, []uuid.UUID{web.ID, uuid.NewV7(), managedOps.ID}); err != nil || !slices.Equal(handles(found), []string{"ops", "web"}) {
		t.Errorf("by ids, by handle: %v, %v", handles(found), err)
	}
	locked(t, s, web.ID)
}

// locked checks the reads that lock a group in a transaction.
func locked(t *testing.T, s groups.Store, id uuid.UUID) {
	t.Helper()
	err := s.InTx(t.Context(), func(ctx context.Context, tx groups.Store) error {
		for _, read := range []func(context.Context, uuid.UUID) (groups.Group, error){tx.ForUpdate, tx.Share} {
			if g, err := read(ctx, id); err != nil || g.ID != id {
				t.Errorf("locked: %+v, %v", g, err)
			}
			if _, err := read(ctx, uuid.NewV7()); !errors.Is(err, identity.ErrNotFound) {
				t.Errorf("a lock of none: %v", err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func updated(t *testing.T, s groups.Store, rows Rows) {
	ctx := t.Context()
	ada, provider := rows.Account(), rows.Provider()
	ops, web := scim("ops", ada, provider, "00g1", day), scim("web", ada, provider, "00g2", day)
	insert(t, s, ops, web)
	if err := s.SetClaim(ctx, web.ID, nil, "", day); err != nil {
		t.Fatal(err)
	}
	change := ops
	change.Handle, change.DisplayName, change.ExternalID, change.UpdatedAt = "platform", "Platform", "00g3", day.Add(time.Hour)
	change.CreatedBy, change.CreatedAt, change.ManagedBy, change.Members = rows.Account(), day.Add(time.Hour), nil, []uuid.UUID{ada}
	if err := s.Update(ctx, change); err != nil {
		t.Fatal(err)
	}
	want := ops
	want.Handle, want.DisplayName, want.ExternalID, want.UpdatedAt = "platform", "Platform", "00g3", day.Add(time.Hour)
	if got, err := s.ByID(ctx, ops.ID); err != nil || !same(got, want) {
		t.Errorf("after the change: %+v, %v; want %+v", got, err, want)
	}
	taken := change
	taken.Handle = "web"
	if err := s.Update(ctx, taken); !errors.Is(err, identity.ErrConflict) {
		t.Errorf("a taken handle: %v", err)
	}
	taken.Handle, taken.ExternalID = "platform", "00g2"
	if err := s.Update(ctx, taken); !errors.Is(err, identity.ErrConflict) {
		t.Errorf("a provider's taken id: %v", err)
	}
	if err := s.Update(ctx, newGroup("ghost", ada, day)); err != nil {
		t.Errorf("a change of none: %v", err)
	}
	if all, _ := s.All(ctx); !slices.Equal(handles(all), []string{"platform", "web"}) {
		t.Errorf("after a change of none: %v", handles(all))
	}
}

func members(t *testing.T, s groups.Store, rows Rows) {
	ctx := t.Context()
	ada, bob, cyd := rows.Account(), rows.Account(), rows.Account()
	ops, web := newGroup("ops", ada, day), newGroup("web", ada, day)
	insert(t, s, ops, web)
	// Bob and Cyd join at once: the tie goes by id.
	for _, m := range []struct {
		user uuid.UUID
		at   time.Time
	}{{cyd, day.Add(time.Minute)}, {ada, day}, {bob, day.Add(time.Minute)}} {
		if added, err := s.AddMember(ctx, ops.ID, m.user, m.at); err != nil || !added {
			t.Fatalf("add: %v, %v", added, err)
		}
	}
	if added, err := s.AddMember(ctx, ops.ID, ada, day.Add(time.Hour)); err != nil || added {
		t.Errorf("added twice: %v, %v", added, err)
	}
	if at, in, err := s.MemberSince(ctx, ops.ID, ada); err != nil || !in || !at.Equal(day) {
		t.Errorf("ada since her first join: %v, %v, %v", at, in, err)
	}
	if _, in, err := s.MemberSince(ctx, web.ID, ada); err != nil || in {
		t.Errorf("ada in web: %v, %v", in, err)
	}
	if _, err := s.AddMember(ctx, uuid.NewV7(), ada, day); err == nil {
		t.Error("a member of no group was stored")
	}
	ghost := uuid.NewV7()
	got, err := s.Members(ctx, []uuid.UUID{ops.ID, web.ID, ghost})
	if want := slices.SortedFunc(slices.Values([]uuid.UUID{bob, cyd}), uuid.UUID.Compare); err != nil || len(got) != 2 ||
		!slices.Equal(got[ops.ID], append([]uuid.UUID{ada}, want...)) || got[web.ID] == nil || len(got[web.ID]) != 0 {
		t.Errorf("members in their order, an empty list for web, none for a ghost: %v, %v", got, err)
	}
	if n, err := s.CountMembers(ctx, ops.ID); err != nil || n != 3 {
		t.Errorf("count: %d, %v", n, err)
	}
	removed(t, s, ops.ID, cyd)
}

// removed checks that member leaves the group once, and that a deleted
// group takes its members along.
func removed(t *testing.T, s groups.Store, group, member uuid.UUID) {
	t.Helper()
	ctx := t.Context()
	if removed, err := s.RemoveMember(ctx, group, member); err != nil || !removed {
		t.Errorf("remove: %v, %v", removed, err)
	}
	if removed, err := s.RemoveMember(ctx, group, member); err != nil || removed {
		t.Errorf("removed twice: %v, %v", removed, err)
	}
	if err := s.Delete(ctx, group); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.CountMembers(ctx, group); n != 0 {
		t.Errorf("members of a deleted group: %d", n)
	}
	if got, _ := s.Members(ctx, []uuid.UUID{group}); len(got) != 0 {
		t.Errorf("a deleted group's members: %v", got)
	}
	if err := s.Delete(ctx, group); err != nil {
		t.Errorf("a second deletion: %v", err)
	}
}

func erased(t *testing.T, s groups.Store, rows Rows) {
	ctx := t.Context()
	ada, bob := rows.Account(), rows.Account()
	kept, own := newGroup("kept", bob, day), newGroup("own", ada, day)
	insert(t, s, kept, own)
	for _, g := range []groups.Group{kept, own} {
		for _, id := range []uuid.UUID{bob, ada} {
			if _, err := s.AddMember(ctx, g.ID, id, day); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := s.EraseMember(ctx, ada, false); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Members(ctx, []uuid.UUID{kept.ID, own.ID})
	if !slices.Equal(got[kept.ID], []uuid.UUID{bob}) || !slices.Equal(got[own.ID], []uuid.UUID{bob}) {
		t.Errorf("after ada's erasure, her groups kept: %v", got)
	}
	if err := s.EraseMember(ctx, bob, true); err != nil {
		t.Fatal(err)
	}
	if all, _ := s.All(ctx); !slices.Equal(handles(all), []string{"own"}) {
		t.Errorf("after the visitor bob's erasure: %v", handles(all))
	}
	if got, _ := s.Members(ctx, []uuid.UUID{own.ID}); len(got[own.ID]) != 0 {
		t.Errorf("bob in ada's group: %v", got)
	}
}

func claimed(t *testing.T, s groups.Store, rows Rows) {
	ctx := t.Context()
	ada, provider, other := rows.Account(), rows.Provider(), rows.Provider()
	second, first, third, managedOps := newGroup("dev", ada, day), newGroup("ops", ada, day), newGroup("qa", ada, day), scim("scim", ada, provider, "00g1", day)
	insert(t, s, first, second, third, managedOps)
	at := day.Add(time.Hour)
	for _, c := range []struct {
		g        groups.Group
		provider uuid.UUID
		claim    string
	}{{second, provider, "dev-team"}, {first, provider, "ops-team"}, {third, other, "ops-team"}} {
		if err := s.SetClaim(ctx, c.g.ID, &c.provider, c.claim, at); err != nil {
			t.Fatal(err)
		}
	}
	want := first
	want.ClaimProvider, want.Claim, want.UpdatedAt = &provider, "ops-team", at
	if got, err := s.ByID(ctx, first.ID); err != nil || !same(got, want) {
		t.Errorf("claimed: %+v, %v", got, err)
	}
	if err := s.SetClaim(ctx, second.ID, &provider, "ops-team", at); !errors.Is(err, identity.ErrConflict) {
		t.Errorf("a provider's taken claim: %v", err)
	}
	if err := s.SetClaim(ctx, managedOps.ID, &provider, "scim", at); !errors.Is(err, identity.ErrConflict) {
		t.Errorf("a SCIM group's claim: %v", err)
	}
	if err := s.SetClaim(ctx, uuid.NewV7(), &provider, "x", at); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("a claim of no group: %v", err)
	}
	var got []groups.Group
	err := s.InTx(ctx, func(ctx context.Context, tx groups.Store) error {
		var err error
		got, err = tx.ClaimGroups(ctx, provider)
		return err
	})
	wantIDs := slices.SortedFunc(slices.Values([]uuid.UUID{first.ID, second.ID}), uuid.UUID.Compare)
	if err != nil || len(got) != 2 || got[0].ID != wantIDs[0] || got[1].ID != wantIDs[1] {
		t.Errorf("the provider's claimed groups by id: %+v, %v", got, err)
	}
	if err := s.SetClaim(ctx, first.ID, nil, "", at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.ByID(ctx, first.ID); got.ClaimProvider != nil || got.Claim != "" || !got.UpdatedAt.Equal(at.Add(time.Hour)) {
		t.Errorf("cleared: %+v", got)
	}
}

func managed(t *testing.T, s groups.Store, rows Rows) {
	ctx := t.Context()
	ada, provider := rows.Account(), rows.Provider()
	second, first := scim("b", ada, provider, "00g2", day.Add(time.Minute)), scim("a", ada, provider, "00g1", day)
	third := scim("c", ada, provider, "00g3", day.Add(time.Minute))
	third.DisplayName = second.DisplayName
	insert(t, s, third, second, first, scim("d", ada, rows.Provider(), "00g1", day), newGroup("e", ada, day))
	tie := handles([]groups.Group{second, third})
	if second.ID.Compare(third.ID) > 0 {
		slices.Reverse(tie)
	}
	byCreation := append([]string{"a"}, tie...)
	for _, c := range []struct {
		name  string
		q     groups.ManagedQuery
		want  []string
		total int
	}{
		{"all by creation, a tie by id", groups.ManagedQuery{Limit: 10}, byCreation, 3},
		{"a page", groups.ManagedQuery{Offset: 1, Limit: 1}, byCreation[1:2], 3},
		{"the count alone", groups.ManagedQuery{Limit: 0}, []string{}, 3},
		{"past the end", groups.ManagedQuery{Offset: 5, Limit: 10}, []string{}, 3},
		{"by name", groups.ManagedQuery{DisplayName: second.DisplayName, Limit: 10}, tie, 2},
		{"by the provider's id", groups.ManagedQuery{ExternalID: "00g1", Limit: 10}, []string{"a"}, 1},
		{"of no group", groups.ManagedQuery{ExternalID: "none", Limit: 10}, []string{}, 0},
	} {
		got, total, err := s.Managed(ctx, provider, c.q)
		if err != nil || !slices.Equal(handles(got), c.want) || total != c.total {
			t.Errorf("%s: %v of %d, %v", c.name, handles(got), total, err)
		}
	}
	eve := rows.Account()
	theirs := scim("f", ada, rows.Provider(), "00g9", day)
	insert(t, s, theirs)
	for _, g := range []uuid.UUID{third.ID, first.ID, theirs.ID} {
		if _, err := s.AddMember(ctx, g, eve, day); err != nil {
			t.Fatal(err)
		}
	}
	var in []groups.Group
	err := s.InTx(ctx, func(ctx context.Context, tx groups.Store) error {
		var err error
		in, err = tx.ManagedOf(ctx, provider, eve)
		return err
	})
	want := []string{"a", "c"}
	if first.ID.Compare(third.ID) > 0 {
		slices.Reverse(want)
	}
	if err != nil || !slices.Equal(handles(in), want) {
		t.Errorf("the provider's groups Eve is in, by id: %v, %v; want %v", handles(in), err, want)
	}
}

func transactions(t *testing.T, s groups.Store, rows Rows) {
	ctx := t.Context()
	ada := rows.Account()
	g := newGroup("ops", ada, day)
	if err := s.Emit(ctx, g.ID); err == nil {
		t.Error("an event outside a transaction was taken; it would go out with no change")
	}
	if err := s.EmitMembers(ctx, g.ID, true, ada); err == nil {
		t.Error("a member's event outside a transaction was taken")
	}
	boom := errors.New("boom")
	err := s.InTx(ctx, func(ctx context.Context, tx groups.Store) error {
		for _, step := range []func() error{
			func() error { return tx.Insert(ctx, g) },
			func() error { _, err := tx.AddMember(ctx, g.ID, ada, day); return err },
			func() error { return tx.Emit(ctx, g.ID) },
			func() error { return tx.EmitMembers(ctx, g.ID, true, ada) },
		} {
			if err := step(); err != nil {
				return err
			}
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("the transaction: %v", err)
	}
	if _, err := s.ByID(ctx, g.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("the failed transaction's group: %v", err)
	}
	if _, in, _ := s.MemberSince(ctx, g.ID, ada); in {
		t.Error("the failed transaction's member stayed")
	}
}
