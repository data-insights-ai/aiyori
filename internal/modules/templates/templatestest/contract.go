// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package templatestest

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
)

// StoreContract is what every store of applied templates holds: the fake
// in its unit test and the postgres store in its integration test. open
// returns an empty store.
func StoreContract(t *testing.T, open func(t *testing.T) applying.Store) {
	t.Run("an applied template reads back as stored", func(t *testing.T) { readsBack(t, open(t)) })
	t.Run("each sees their own, admins the organization's, newest first", func(t *testing.T) { visible(t, open(t)) })
	t.Run("erasing deletes the owned and forgets the applier", func(t *testing.T) { erased(t, open(t)) })
	t.Run("erasing takes the person's id out of every value", func(t *testing.T) { unnamed(t, open(t)) })
	t.Run("an update replaces only what it read", func(t *testing.T) { replaced(t, open(t)) })
	t.Run("one update at a time has the row", func(t *testing.T) { claimed(t, open(t)) })
	t.Run("the invitations sent afterwards are kept by id", func(t *testing.T) { invited(t, open(t)) })
	t.Run("a removed applied template is gone", func(t *testing.T) { deleted(t, open(t)) })
}

func invited(t *testing.T, s applying.Store) {
	ada := uuid.NewV7()
	a, other := applied(ada, ada), applied(ada, ada)
	a.Parts = append(a.Parts,
		applying.AppliedPart{Index: 3, Kind: "channel", ID: uuid.NewV7(), Created: true},
		applying.AppliedPart{Index: 4, Kind: "channel", ID: uuid.NewV7(), Created: true})
	room, second := a.Parts[1].ID, a.Parts[2].ID
	insert(t, s, a, other)
	ev := templates.AppliedEvent{AppliedID: a.ID, OwnerID: ada}
	eve, bob := uuid.NewV7(), uuid.NewV7()
	for _, issued := range []map[uuid.UUID][]uuid.UUID{{room: {eve}, second: {eve}}, {room: {bob}}} {
		if err := s.AddInvitations(t.Context(), a.ID, issued, ev); err != nil {
			t.Fatal(err)
		}
	}
	a.Parts[1].Invitations, a.Parts[2].Invitations = []uuid.UUID{eve, bob}, []uuid.UUID{eve}
	got, err := s.Applied(t.Context(), a.ID)
	if err != nil || !reflect.DeepEqual(got.Parts, a.Parts) {
		t.Errorf("read %+v, %v", got.Parts, err)
	}
	got, err = s.Applied(t.Context(), other.ID)
	if err != nil || !reflect.DeepEqual(got.Parts, other.Parts) {
		t.Errorf("another: %+v, %v", got.Parts, err)
	}
	err = s.AddInvitations(t.Context(), uuid.NewV7(), map[uuid.UUID][]uuid.UUID{room: {eve}}, ev)
	if !errors.Is(err, templates.ErrNotFound) {
		t.Errorf("one not there: %v", err)
	}
}

func deleted(t *testing.T, s applying.Store) {
	ada := uuid.NewV7()
	a, other := applied(ada, ada), applied(ada, ada)
	joined := at.Add(time.Minute)
	a.Parts = append(a.Parts, applying.AppliedPart{Index: 1, Kind: "membership", ID: uuid.NewV7(), Created: true, Joined: &joined})
	insert(t, s, a, other)
	got, err := s.Applied(t.Context(), a.ID)
	if err != nil || len(got.Parts) != 2 || got.Parts[1].Joined == nil || !got.Parts[1].Joined.Equal(joined) {
		t.Fatalf("read %+v, %v", got, err)
	}
	if err := s.Claim(t.Context(), got, joined); err != nil {
		t.Fatal(err)
	}
	err = s.Delete(t.Context(), a.ID, time.Time{}, templates.AppliedEvent{AppliedID: a.ID, OwnerID: ada})
	if !errors.Is(err, templates.ErrStale) {
		t.Errorf("claimed by another: %v", err)
	}
	err = s.Delete(t.Context(), a.ID, joined, templates.AppliedEvent{AppliedID: a.ID, OwnerID: ada})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Applied(t.Context(), a.ID); !errors.Is(err, templates.ErrNotFound) {
		t.Errorf("read after removing: %v", err)
	}
	if _, err := s.Applied(t.Context(), other.ID); err != nil {
		t.Errorf("another: %v", err)
	}
	err = s.Delete(t.Context(), a.ID, joined, templates.AppliedEvent{AppliedID: a.ID, OwnerID: ada})
	if !errors.Is(err, templates.ErrNotFound) {
		t.Errorf("removed twice: %v", err)
	}
}

var at = time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)

func applied(by, owner uuid.UUID) applying.Applied {
	return applying.Applied{
		ID: uuid.NewV7(), TemplateID: "daily-standup", Source: templates.SourceShipped, Version: 1,
		Values: map[string]any{"questions": "What blocks you?"}, AppliedBy: by, OwnerID: owner, AppliedAt: at,
		Parts: []applying.AppliedPart{{Index: 0, Kind: "agent", ID: uuid.NewV7(), Created: true, Hash: "h"}},
	}
}

func insert(t *testing.T, s applying.Store, all ...applying.Applied) {
	t.Helper()
	for _, a := range all {
		if err := s.Insert(t.Context(), a, templates.AppliedEvent{AppliedID: a.ID, OwnerID: a.OwnerID}); err != nil {
			t.Fatal(err)
		}
	}
}

func readsBack(t *testing.T, s applying.Store) {
	ada := uuid.NewV7()
	a := applied(ada, ada)
	insert(t, s, a)
	got, err := s.Applied(t.Context(), a.ID)
	if err != nil || got.TemplateID != a.TemplateID || got.Version != 1 || got.AppliedBy != ada || got.OwnerID != ada ||
		!got.AppliedAt.Equal(at) || got.Values["questions"] != "What blocks you?" || !reflect.DeepEqual(got.Parts, a.Parts) {
		t.Errorf("read %+v, %v", got, err)
	}
	if _, err := s.Applied(t.Context(), uuid.NewV7()); !errors.Is(err, templates.ErrNotFound) {
		t.Errorf("another: %v", err)
	}
}

func visible(t *testing.T, s applying.Store) {
	ada, bob := uuid.NewV7(), uuid.NewV7()
	own, org, other := applied(ada, ada), applied(ada, uuid.UUID{}), applied(bob, bob)
	insert(t, s, own, org, other)
	got, err := s.Visible(t.Context(), ada, false, uuid.UUID{}, 10)
	if err != nil || len(got) != 2 || got[0].ID != org.ID || got[1].ID != own.ID {
		t.Errorf("ada %+v, %v", got, err)
	}
	got, err = s.Visible(t.Context(), uuid.NewV7(), true, uuid.UUID{}, 10)
	if err != nil || len(got) != 1 || got[0].ID != org.ID {
		t.Errorf("an admin %+v, %v", got, err)
	}
	got, err = s.Visible(t.Context(), ada, false, org.ID, 1)
	if err != nil || len(got) != 1 || got[0].ID != own.ID {
		t.Errorf("the next page %+v, %v", got, err)
	}
}

func erased(t *testing.T, s applying.Store) {
	ada := uuid.NewV7()
	own, org := applied(ada, ada), applied(ada, uuid.UUID{})
	insert(t, s, own, org)
	owned, err := s.OwnedBy(t.Context(), ada)
	if err != nil || len(owned) != 1 || owned[0].ID != own.ID {
		t.Errorf("owned %+v, %v", owned, err)
	}
	if err := s.ErasePerson(t.Context(), ada); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Applied(t.Context(), own.ID); !errors.Is(err, templates.ErrNotFound) {
		t.Errorf("the owned one: %v", err)
	}
	got, err := s.Applied(t.Context(), org.ID)
	if err != nil || got.AppliedBy != (uuid.UUID{}) {
		t.Errorf("the organization's %+v, %v", got, err)
	}
}

func unnamed(t *testing.T, s applying.Store) {
	ada, bob := uuid.NewV7(), uuid.NewV7()
	a, other := applied(bob, bob), applied(bob, bob)
	a.Values = map[string]any{
		"lead": ada.String(), "team": []any{ada.String(), bob.String()}, "alone": []any{ada.String()}, "text": "Ask <@" + ada.String() + ">.",
	}
	// A release before kept an id as the caller had spelled it.
	loud, bare := applied(bob, bob), applied(bob, bob)
	loud.Values = map[string]any{"lead": strings.ToUpper(ada.String()), "text": "Ask " + strings.ToUpper(ada.String()) + "."}
	bare.Values = map[string]any{"team": []any{strings.ReplaceAll(ada.String(), "-", ""), bob.String()}}
	insert(t, s, a, other, loud, bare)
	if err := s.ErasePerson(t.Context(), ada); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[uuid.UUID]map[string]any{
		loud.ID: {"text": "Ask " + uuid.UUID{}.String() + "."}, bare.ID: {"team": []any{bob.String()}},
	} {
		got, err := s.Applied(t.Context(), id)
		if err != nil || !reflect.DeepEqual(got.Values, want) {
			t.Errorf("in another spelling: %v, %v", got.Values, err)
		}
	}
	got, err := s.Applied(t.Context(), a.ID)
	want := map[string]any{"team": []any{bob.String()}, "text": "Ask <@" + uuid.UUID{}.String() + ">."}
	if err != nil || !reflect.DeepEqual(got.Values, want) {
		t.Errorf("values %v, %v", got.Values, err)
	}
	got, err = s.Applied(t.Context(), other.ID)
	if err != nil || !reflect.DeepEqual(got.Values, other.Values) {
		t.Errorf("another: %v, %v", got.Values, err)
	}
}

func replaced(t *testing.T, s applying.Store) {
	ada := uuid.NewV7()
	a, other := applied(ada, ada), applied(ada, ada)
	insert(t, s, a, other)
	was, err := s.Applied(t.Context(), a.ID)
	if err != nil {
		t.Fatal(err)
	}
	next, ev := was, templates.AppliedEvent{AppliedID: a.ID, OwnerID: ada}
	next.Version, next.Values = 2, map[string]any{"questions": "What now?"}
	next.Parts = []applying.AppliedPart{
		{Index: 1, Kind: "agent", ID: a.Parts[0].ID, Created: true, Hash: "i", Key: "as:direct", Direct: uuid.NewV7()},
		{Index: 2, Kind: "workflow", ID: uuid.NewV7(), Created: true, Hash: "j", Key: "name:Report", Obsolete: true},
	}
	if err := s.Replace(t.Context(), was, next, ev); err != nil {
		t.Fatal(err)
	}
	got, err := s.Applied(t.Context(), a.ID)
	if err != nil || got.Version != 2 || got.Values["questions"] != "What now?" || !reflect.DeepEqual(got.Parts, next.Parts) || got.AppliedBy != ada {
		t.Errorf("read %+v, %v", got, err)
	}
	if err := s.Replace(t.Context(), was, next, ev); !errors.Is(err, templates.ErrStale) {
		t.Errorf("on what was read before: %v", err)
	}
	was.ID = uuid.NewV7()
	if err := s.Replace(t.Context(), was, next, ev); !errors.Is(err, templates.ErrNotFound) {
		t.Errorf("one not there: %v", err)
	}
	got, err = s.Applied(t.Context(), other.ID)
	if err != nil || got.Version != 1 {
		t.Errorf("another: %+v, %v", got, err)
	}
}

func claimed(t *testing.T, s applying.Store) {
	ada := uuid.NewV7()
	a := applied(ada, ada)
	a.Parts = append(a.Parts, applying.AppliedPart{Index: 1, Kind: "document", ID: uuid.NewV7(), Created: true, Hash: "h", Written: &at})
	insert(t, s, a)
	was, err := s.Applied(t.Context(), a.ID)
	if err != nil || !was.Claimed.IsZero() {
		t.Fatalf("read %+v, %v", was, err)
	}
	since, later := at.Add(time.Minute), at.Add(time.Hour)
	if err := s.Claim(t.Context(), was, since); err != nil {
		t.Fatal(err)
	}
	if err := s.Claim(t.Context(), was, later); !errors.Is(err, templates.ErrStale) {
		t.Errorf("claimed twice: %v", err)
	}
	if err := s.Replace(t.Context(), was, was, templates.AppliedEvent{AppliedID: a.ID, OwnerID: ada}); !errors.Is(err, templates.ErrStale) {
		t.Errorf("replaced beside the claim: %v", err)
	}
	restored := a.Parts[1]
	restored.Hash, restored.Written = "i", &later
	if err := s.Release(t.Context(), a.ID, later, []applying.AppliedPart{restored}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Applied(t.Context(), a.ID)
	if err != nil || !got.Claimed.Equal(since) || got.Parts[1].Hash != "h" {
		t.Errorf("released by another: %+v, %v", got, err)
	}
	if err := s.Release(t.Context(), a.ID, since, []applying.AppliedPart{restored}); err != nil {
		t.Fatal(err)
	}
	got, err = s.Applied(t.Context(), a.ID)
	if err != nil || !got.Claimed.IsZero() || got.Parts[0].Hash != "h" || got.Parts[1].Hash != "i" || !got.Parts[1].Written.Equal(later) {
		t.Errorf("released: %+v, %v", got, err)
	}
	was.ID = uuid.NewV7()
	if err := s.Claim(t.Context(), was, since); !errors.Is(err, templates.ErrNotFound) {
		t.Errorf("one not there: %v", err)
	}
}
