// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// An erased account is a person's row without an address or an id
// identity no longer knows; a person with an address, an assistant and a
// service account, which have none, are not.
func TestErasedAmongNamesTheErasedAccounts(t *testing.T) {
	erased, unknown, person, bot, service := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	known := []identity.User{
		{ID: erased, Kind: identity.KindPerson}, {ID: person, Kind: identity.KindPerson, Email: "ada@example.org"},
		{ID: bot, Kind: identity.KindAssistant}, {ID: service, Kind: identity.KindService},
	}

	got := identity.ErasedAmong([]uuid.UUID{erased, unknown, person, bot, service}, known)
	if !slices.Equal(got, []uuid.UUID{erased, unknown}) {
		t.Errorf("erased %v, want %v and %v", got, erased, unknown)
	}
}

// erasures is identity's list of erased accounts and the accounts it knows.
type erasures struct {
	erased []uuid.UUID
	known  []identity.User
}

func (e erasures) ErasedAfter(_ context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return pageAfter(e.erased, after, limit), nil
}

func (e erasures) AccountsOf(_ context.Context, ids []uuid.UUID) ([]identity.User, error) {
	return slices.DeleteFunc(slices.Clone(e.known), func(u identity.User) bool { return !slices.Contains(ids, u.ID) }), nil
}

// pageAfter is a page of sorted ids after the cursor.
func pageAfter(ids []uuid.UUID, after uuid.UUID, limit int) []uuid.UUID {
	ids = slices.SortedFunc(slices.Values(ids), uuid.UUID.Compare)
	ids = slices.DeleteFunc(ids, func(id uuid.UUID) bool { return id.Compare(after) <= 0 })
	return ids[:min(limit, len(ids))]
}

// The sweep hands on identity's erased accounts page by page; a demo's
// also the ids the module names that identity no longer knows, but not a
// living person; without identity it refuses.
func TestTheErasedSweepHandsOnEveryErasedAccount(t *testing.T) {
	gone := []uuid.UUID{uuid.NewV7(), uuid.NewV7(), uuid.NewV7()}
	visitor, ada := uuid.NewV7(), uuid.NewV7()
	named := func(_ context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
		return pageAfter([]uuid.UUID{visitor, ada}, after, limit), nil
	}
	people := erasures{erased: gone, known: []identity.User{{ID: ada, Kind: identity.KindPerson, Email: "ada@example.org"}}}
	var got []uuid.UUID
	forget := func(_ context.Context, ids []uuid.UUID) (int, error) { got = append(got, ids...); return len(ids), nil }

	n, err := identity.ErasedSweep{Erasures: people, Named: named, Page: 2}.Forget(t.Context(), forget)
	if err != nil || n != 3 || !slices.Equal(got, pageAfter(gone, uuid.UUID{}, 3)) {
		t.Errorf("a sweep forgot %d of %v, %v; want %v", n, got, err, gone)
	}
	got = nil
	n, err = identity.ErasedSweep{Erasures: people, Named: named, Demo: true, Page: 1}.Forget(t.Context(), forget)
	if err != nil || n != 4 || !slices.Contains(got, visitor) || slices.Contains(got, ada) {
		t.Errorf("a demo's sweep forgot %d of %v, %v", n, got, err)
	}
	_, err = identity.ErasedSweep{}.Forget(t.Context(), forget)
	if !errors.Is(err, identity.ErrNoErasures) {
		t.Errorf("without identity: %v", err)
	}
}
