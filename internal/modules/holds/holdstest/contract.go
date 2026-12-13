// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package holdstest

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/holds"
)

// StoreContract is what every holds.Store holds: this package's fake in
// its unit test and the postgres store in its integration test, so the
// fake cannot drift from the real store. open returns an empty store.
func StoreContract(t *testing.T, open func(t *testing.T) holds.Store) {
	t.Run("a hold kept with what it names, active at version 1", func(t *testing.T) { kept(t, open(t)) })
	t.Run("a change only from the version read while active, a release once", func(t *testing.T) { changed(t, open(t)) })
	t.Run("newest first by page, those in force, a custodian's", func(t *testing.T) { listed(t, open(t)) })
	t.Run("an erasure empties released holds only, a forgotten actor", func(t *testing.T) { erased(t, open(t)) })
	t.Run("the settings, empty before any", func(t *testing.T) { settings(t, open(t)) })
	t.Run("the steps with their reasons, newest first, their actor forgotten", func(t *testing.T) { steps(t, open(t)) })
	t.Run("the lock and events only in a transaction, which keeps nothing when it fails", func(t *testing.T) { holdTransactions(t, open(t)) })
}

// custodians, in one channel.
func newHold(custodians ...holds.Custodian) holds.Hold {
	return holds.Hold{
		ID: uuid.NewV7(), Matter: "Acme", Description: "d", From: now.Add(-time.Hour), CreatedBy: uuid.NewV7(), CreatedAt: now, UpdatedAt: now,
		Custodians: custodians, Channels: []uuid.UUID{uuid.NewV7()},
	}
}

func custodian(name string) holds.Custodian {
	return holds.Custodian{PersonID: uuid.NewV7(), Name: name, Email: name + "@example.org"}
}

// insertHolds stores hs in one transaction under the holds lock, as the
// service does.
func insertHolds(t *testing.T, s holds.Store, hs ...holds.Hold) {
	t.Helper()
	err := s.InTx(t.Context(), func(ctx context.Context, tx holds.Store) error {
		if err := tx.LockHolds(ctx); err != nil {
			return err
		}
		for _, h := range hs {
			if err := tx.InsertHold(ctx, h); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func release(t *testing.T, s holds.Store, id uuid.UUID) {
	t.Helper()
	if ok, err := s.ReleaseHold(t.Context(), id, uuid.NewV7(), now.Add(time.Hour)); err != nil || !ok {
		t.Fatalf("the release: %v, %v", ok, err)
	}
}

func holdIDs(hs []holds.Hold) []uuid.UUID {
	out := make([]uuid.UUID, len(hs))
	for i, h := range hs {
		out[i] = h.ID
	}
	return out
}

func kept(t *testing.T, s holds.Store) {
	ctx := t.Context()
	h := newHold(custodian("Bea"), custodian("Ada"))
	h.To, h.Channels = now.Add(time.Hour), []uuid.UUID{uuid.NewV7(), uuid.NewV7()}
	slices.Reverse(h.Channels)
	stored := h
	stored.ReleasedBy, stored.ReleasedAt, stored.Version = uuid.NewV7(), now, 7
	open := newHold()
	open.From, open.Channels, open.CreatedBy = time.Time{}, nil, uuid.UUID{}
	insertHolds(t, s, stored, open)
	got, err := s.Hold(ctx, h.ID)
	if err != nil || got.Matter != "Acme" || got.Description != "d" || !got.From.Equal(h.From) || !got.To.Equal(h.To) || got.CreatedBy != h.CreatedBy ||
		!got.CreatedAt.Equal(now) || !got.UpdatedAt.Equal(now) || !got.Active() || got.ReleasedBy != (uuid.UUID{}) || got.Version != 1 {
		t.Errorf("a new hold, active at version 1: %+v, %v", got, err)
	}
	if want := []holds.Custodian{h.Custodians[1], h.Custodians[0]}; !slices.Equal(got.Custodians, want) {
		t.Errorf("the custodians, by name: %+v", got.Custodians)
	}
	if !slices.Equal(got.Channels, slices.SortedFunc(slices.Values(h.Channels), uuid.UUID.Compare)) {
		t.Errorf("the channels, by id: %v", got.Channels)
	}
	got, err = s.Hold(ctx, open.ID)
	if err != nil || !got.From.IsZero() || !got.To.IsZero() || got.CreatedBy != (uuid.UUID{}) || got.Channels == nil || len(got.Channels) != 0 ||
		got.Custodians == nil || len(got.Custodians) != 0 {
		t.Errorf("open, of no one: %+v, %v", got, err)
	}
	if _, err := s.Hold(ctx, uuid.NewV7()); !errors.Is(err, holds.ErrNotFound) {
		t.Errorf("none: %v", err)
	}
}

func changed(t *testing.T, s holds.Store) {
	ctx := t.Context()
	h := newHold(custodian("Ada"))
	insertHolds(t, s, h)
	change := h
	change.Matter, change.Description, change.Custodians, change.Channels = "Acme v. Example", "", []holds.Custodian{custodian("Bob")}, nil
	change.From, change.To, change.UpdatedAt = time.Time{}, now.Add(time.Hour), now.Add(time.Minute)
	change.CreatedBy, change.CreatedAt = uuid.NewV7(), now.Add(time.Minute)
	if ok, err := s.UpdateHold(ctx, change, 1); err != nil || !ok {
		t.Fatalf("the update from version 1: %v, %v", ok, err)
	}
	got, _ := s.Hold(ctx, h.ID)
	if got.Matter != change.Matter || got.Description != "" || !slices.Equal(got.Custodians, change.Custodians) || len(got.Channels) != 0 ||
		!got.From.IsZero() || !got.To.Equal(change.To) || !got.UpdatedAt.Equal(change.UpdatedAt) || got.Version != 2 ||
		got.CreatedBy != h.CreatedBy || !got.CreatedAt.Equal(now) {
		t.Errorf("the definition changed, the creation kept: %+v", got)
	}
	if ok, err := s.UpdateHold(ctx, change, 1); err != nil || ok {
		t.Errorf("a stale update: %v, %v", ok, err)
	}
	if ok, err := s.UpdateHold(ctx, newHold(), 1); err != nil || ok {
		t.Errorf("an update of none: %v, %v", ok, err)
	}
	by, at := uuid.NewV7(), now.Add(time.Hour)
	if ok, err := s.ReleaseHold(ctx, h.ID, by, at); err != nil || !ok {
		t.Fatalf("the release: %v, %v", ok, err)
	}
	got, _ = s.Hold(ctx, h.ID)
	if got.Active() || got.ReleasedBy != by || !got.ReleasedAt.Equal(at) || !got.UpdatedAt.Equal(at) || got.Version != 3 || got.Matter != change.Matter {
		t.Errorf("released: %+v", got)
	}
	if ok, err := s.ReleaseHold(ctx, h.ID, by, at); err != nil || ok {
		t.Errorf("released twice: %v, %v", ok, err)
	}
	if ok, err := s.UpdateHold(ctx, change, 3); err != nil || ok {
		t.Errorf("a released hold changed: %v, %v", ok, err)
	}
	if ok, err := s.ReleaseHold(ctx, uuid.NewV7(), by, at); err != nil || ok {
		t.Errorf("a release of none: %v, %v", ok, err)
	}
}

func listed(t *testing.T, s holds.Store) {
	ctx := t.Context()
	ada, bob := custodian("Ada"), custodian("Bob")
	a, b, c := newHold(ada), newHold(ada, bob), newHold(bob)
	insertHolds(t, s, a, b, c)
	release(t, s, b.ID)
	if page, err := s.Holds(ctx, uuid.Max(), 2); err != nil || !slices.Equal(holdIDs(page), []uuid.UUID{c.ID, b.ID}) || len(page[1].Custodians) != 2 {
		t.Errorf("the first page, newest first: %+v, %v", page, err)
	}
	if page, _ := s.Holds(ctx, b.ID, 10); !slices.Equal(holdIDs(page), []uuid.UUID{a.ID}) {
		t.Errorf("older than the second: %+v", page)
	}
	if active, err := s.ActiveHolds(ctx); err != nil || !slices.Equal(holdIDs(active), []uuid.UUID{a.ID, c.ID}) || len(active[1].Channels) != 1 {
		t.Errorf("in force, by id: %+v, %v", active, err)
	}
	if of, err := s.HoldsOfCustodian(ctx, ada.PersonID); err != nil || !slices.Equal(holdIDs(of), []uuid.UUID{a.ID, b.ID}) {
		t.Errorf("ada's, released too: %+v, %v", of, err)
	}
	if of, err := s.HoldsOfCustodian(ctx, uuid.NewV7()); err != nil || len(of) != 0 {
		t.Errorf("of no one's: %+v, %v", of, err)
	}
}

func erased(t *testing.T, s holds.Store) {
	ctx := t.Context()
	ada, bob := custodian("Ada"), custodian("Bob")
	active, released := newHold(ada), newHold(ada, bob)
	insertHolds(t, s, active, released)
	release(t, s, released.ID)
	if err := s.EraseCustodian(ctx, ada.PersonID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Hold(ctx, active.ID); !slices.Equal(got.Custodians, []holds.Custodian{ada}) {
		t.Errorf("an active hold lost its custodian: %+v", got.Custodians)
	}
	erasedAda := holds.Custodian{PersonID: ada.PersonID}
	if got, _ := s.Hold(ctx, released.ID); !slices.Equal(got.Custodians, []holds.Custodian{erasedAda, bob}) {
		t.Errorf("a released hold kept an erased custodian, or lost another: %+v", got.Custodians)
	}
	compliance := active.CreatedBy
	if err := s.SaveSettings(ctx, holds.Settings{EncryptedChannelsForbidden: true, UpdatedBy: compliance, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	both := newHold()
	both.CreatedBy = compliance
	insertHolds(t, s, both)
	if ok, err := s.ReleaseHold(ctx, both.ID, compliance, now); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := s.ForgetActor(ctx, compliance); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Hold(ctx, both.ID); got.CreatedBy != (uuid.UUID{}) || got.ReleasedBy != (uuid.UUID{}) || !got.ReleasedAt.Equal(now) {
		t.Errorf("created and released by the forgotten: %+v", got)
	}
	if got, _ := s.Hold(ctx, released.ID); got.CreatedBy != released.CreatedBy || got.ReleasedBy == (uuid.UUID{}) {
		t.Errorf("another's: %+v", got)
	}
	if set, _ := s.Settings(ctx); set.UpdatedBy != (uuid.UUID{}) || !set.EncryptedChannelsForbidden {
		t.Errorf("the settings the forgotten saved: %+v", set)
	}
}

func settings(t *testing.T, s holds.Store) {
	ctx := t.Context()
	if set, err := s.Settings(ctx); err != nil || set != (holds.Settings{}) {
		t.Errorf("before any: %+v, %v", set, err)
	}
	for _, want := range []holds.Settings{
		{EncryptedChannelsForbidden: true, UpdatedBy: uuid.NewV7(), UpdatedAt: now},
		{UpdatedAt: now.Add(time.Hour)},
	} {
		if err := s.SaveSettings(ctx, want); err != nil {
			t.Fatal(err)
		}
		if got, err := s.Settings(ctx); err != nil || got.EncryptedChannelsForbidden != want.EncryptedChannelsForbidden || got.UpdatedBy != want.UpdatedBy ||
			!got.UpdatedAt.Equal(want.UpdatedAt) {
			t.Errorf("saved %+v, read %+v, %v", want, got, err)
		}
	}
}

func holdTransactions(t *testing.T, s holds.Store) {
	ctx := t.Context()
	h := newHold(custodian("Ada"))
	if err := s.LockHolds(ctx); err == nil {
		t.Error("the holds lock outside a transaction")
	}
	if err := s.Changed(ctx, h.ID, []uuid.UUID{h.CreatedBy}); err == nil {
		t.Error("an event outside a transaction was taken; it would go out with no change")
	}
	boom := errors.New("boom")
	err := s.InTx(ctx, func(ctx context.Context, tx holds.Store) error {
		if err := tx.LockHolds(ctx); err != nil {
			return err
		}
		if err := tx.InsertHold(ctx, h); err != nil {
			return err
		}
		if err := tx.Changed(ctx, h.ID, []uuid.UUID{h.CreatedBy}); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("the transaction: %v", err)
	}
	if _, err := s.Hold(ctx, h.ID); !errors.Is(err, holds.ErrNotFound) {
		t.Errorf("the failed transaction's hold: %v", err)
	}
}

func steps(t *testing.T, s holds.Store) {
	ctx := t.Context()
	h, actor := newHold(), uuid.NewV7()
	insertHolds(t, s, h)
	created := holds.Step{ID: uuid.NewV7(), HoldID: h.ID, Action: holds.StepCreated, ActorID: actor, Reason: "why", At: now}
	exported := holds.Step{
		ID: uuid.NewV7(), HoldID: h.ID, Action: holds.StepExportRequested, ActorID: actor, Reason: "for court", ExportID: uuid.NewV7(), At: now,
	}
	set := holds.Step{ID: uuid.NewV7(), Action: holds.StepSettingsUpdated, ActorID: actor, Reason: "policy", At: now}
	err := s.InTx(ctx, func(ctx context.Context, tx holds.Store) error {
		return errors.Join(tx.InsertStep(ctx, created), tx.InsertStep(ctx, exported), tx.InsertStep(ctx, set))
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.Steps(ctx, h.ID); err != nil || !slices.EqualFunc(got, []holds.Step{exported, created}, sameStep) {
		t.Errorf("the hold's steps: %+v, %v", got, err)
	}
	if got, err := s.Steps(ctx, uuid.UUID{}); err != nil || !slices.EqualFunc(got, []holds.Step{set}, sameStep) {
		t.Errorf("the settings' steps: %+v, %v", got, err)
	}
	if err := s.ForgetActor(ctx, actor); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Steps(ctx, h.ID); len(got) != 2 || got[0].ActorID != (uuid.UUID{}) || got[1].Reason != "why" {
		t.Errorf("after the actor's erasure: %+v", got)
	}
}

// sameStep compares steps with their times as instants, which the
// database reads back in its own zone.
func sameStep(a, b holds.Step) bool {
	a.At, b.At = a.At.UTC(), b.At.UTC()
	return a == b
}
