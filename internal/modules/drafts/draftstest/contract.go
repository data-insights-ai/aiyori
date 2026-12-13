// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package draftstest

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts"
)

// StoreContract is what every drafts.Store holds: this package's fake in
// its unit test and the postgres store in its integration test, so the
// fake cannot drift from the real store. open returns an empty store.
func StoreContract(t *testing.T, open func(t *testing.T) drafts.Store) {
	t.Run("one draft per person and place", func(t *testing.T) { onePerPlace(t, open(t)) })
	t.Run("deleting by place or id", func(t *testing.T) { deleting(t, open(t)) })
	t.Run("the list, the summary and the export", func(t *testing.T) { listing(t, open(t)) })
	t.Run("a failed transaction keeps nothing", func(t *testing.T) { rollback(t, open(t)) })
}

// at is a time the database keeps exactly: microseconds, UTC.
func at(minute int) time.Time { return time.Date(2026, 12, 1, 9, minute, 0, 0, time.UTC) }

func save(t *testing.T, s drafts.Store, user uuid.UUID, place drafts.Place, text string, minute int) drafts.Draft {
	t.Helper()
	d, err := s.SaveDraft(t.Context(), drafts.Draft{ID: uuid.NewV7(), UserID: user, Place: place, Markdown: text, UpdatedAt: at(minute)})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func onePerPlace(t *testing.T, s drafts.Store) {
	ada, bob, channel := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	place, thread := drafts.Place{ChannelID: channel}, drafts.Place{ChannelID: channel, ThreadRootID: uuid.NewV7()}
	first := save(t, s, ada, place, "one", 1)
	again := save(t, s, ada, place, "two", 2)
	if again.ID != first.ID || again.Markdown != "two" || !again.UpdatedAt.Equal(at(2)) {
		t.Errorf("a second save of the place: %+v, first %+v", again, first)
	}
	if other := save(t, s, ada, thread, "reply", 3); other.ID == first.ID {
		t.Error("the thread shares the channel's draft")
	}
	save(t, s, bob, place, "bob's", 4)
	if d, err := s.DraftAt(t.Context(), ada, place); err != nil || d.ID != first.ID || d.Markdown != "two" || d.ThreadRootID != (uuid.UUID{}) {
		t.Errorf("ada's draft of the channel: %+v, %v", d, err)
	}
	if _, err := s.DraftAt(t.Context(), ada, drafts.Place{ChannelID: uuid.NewV7()}); !errors.Is(err, drafts.ErrNotFound) {
		t.Errorf("a place without a draft: %v", err)
	}
	if n, err := s.CountDrafts(t.Context(), ada); err != nil || n != 2 {
		t.Errorf("ada's count: %d, %v", n, err)
	}
}

func deleting(t *testing.T, s drafts.Store) {
	ada, bob, channel := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	place, thread := drafts.Place{ChannelID: channel}, drafts.Place{ChannelID: channel, ThreadRootID: uuid.NewV7()}
	kept := save(t, s, ada, place, "kept", 1)
	save(t, s, ada, thread, "gone", 2)
	if err := s.DeleteDraftAt(t.Context(), ada, thread); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DraftAt(t.Context(), ada, thread); !errors.Is(err, drafts.ErrNotFound) {
		t.Errorf("the thread's draft after its deletion: %v", err)
	}
	if _, err := s.DeleteDraft(t.Context(), bob, kept.ID); !errors.Is(err, drafts.ErrNotFound) {
		t.Errorf("bob deleted ada's draft: %v", err)
	}
	if d, err := s.DeleteDraft(t.Context(), ada, kept.ID); err != nil || d.ID != kept.ID || d.Markdown != "kept" {
		t.Errorf("ada's deletion: %+v, %v", d, err)
	}
	if _, err := s.DeleteDraft(t.Context(), ada, kept.ID); !errors.Is(err, drafts.ErrNotFound) {
		t.Errorf("a second deletion: %v", err)
	}
}

func listing(t *testing.T, s drafts.Store) {
	ada, bob, general, random := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	older := save(t, s, ada, drafts.Place{ChannelID: general}, strings.Repeat("ü", 10), 1)
	newer := save(t, s, ada, drafts.Place{ChannelID: random}, "short", 2)
	save(t, s, bob, drafts.Place{ChannelID: general}, "bob's", 3)
	list, err := s.DraftsOf(t.Context(), module.Listing{UserID: ada, Limit: 10}, 4)
	if err != nil || len(list) != 2 || list[0].ID != newer.ID || list[1].ID != older.ID || list[1].Markdown != "üüüü" {
		t.Errorf("ada's list, newest first, cut to 4 characters: %+v, %v", list, err)
	}
	page, err := s.DraftsOf(t.Context(), module.Listing{UserID: ada, After: &module.Key{At: newer.UpdatedAt, ID: newer.ID}, Limit: 10}, 100)
	if err != nil || len(page) != 1 || page[0].ID != older.ID {
		t.Errorf("behind the newest: %+v, %v", page, err)
	}
	if only, _ := s.DraftsOf(t.Context(), module.Listing{UserID: ada, Channels: []uuid.UUID{general}, Limit: 1}, 100); len(only) != 1 || only[0].ID != older.ID {
		t.Errorf("within general: %+v", only)
	}
	want := slices.SortedFunc(slices.Values([]uuid.UUID{general, random}), uuid.UUID.Compare)
	if got, err := s.Summary(t.Context(), ada, nil); err != nil || got.Drafts != 2 || !slices.Equal(got.Channels, want) {
		t.Errorf("ada's summary: %+v, %v", got, err)
	}
	if got, _ := s.Summary(t.Context(), ada, []uuid.UUID{random}); got.Drafts != 1 || !slices.Equal(got.Channels, []uuid.UUID{random}) {
		t.Errorf("ada's summary within random: %+v", got)
	}
	all, err := s.AllOf(t.Context(), ada)
	isOlder := func(d drafts.Draft) bool { return d.Markdown == older.Markdown }
	if err != nil || len(all) != 2 || all[0].ID.Compare(all[1].ID) > 0 || !slices.ContainsFunc(all, isOlder) {
		t.Errorf("ada's export, by id and in full: %+v, %v", all, err)
	}
	if err := s.ErasePerson(t.Context(), ada); err != nil {
		t.Fatal(err)
	}
	if all, _ := s.AllOf(t.Context(), ada); len(all) != 0 {
		t.Errorf("ada's drafts after her erasure: %+v", all)
	}
	if n, _ := s.CountDrafts(t.Context(), bob); n != 1 {
		t.Errorf("bob's drafts after ada's erasure: %d", n)
	}
}

func rollback(t *testing.T, s drafts.Store) {
	ada, place := uuid.NewV7(), drafts.Place{ChannelID: uuid.NewV7()}
	boom := errors.New("boom")
	err := s.InTx(t.Context(), func(ctx context.Context, tx drafts.Store) error {
		if _, err := tx.SaveDraft(ctx, drafts.Draft{ID: uuid.NewV7(), UserID: ada, Place: place, Markdown: "lost", UpdatedAt: at(1)}); err != nil {
			return err
		}
		if err := tx.Emit(ctx, drafts.Event{Type: drafts.DraftsChanged, UserID: ada}); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("the transaction: %v", err)
	}
	if _, err := s.DraftAt(t.Context(), ada, place); !errors.Is(err, drafts.ErrNotFound) {
		t.Errorf("the draft of the failed transaction: %v", err)
	}
	if err := s.Emit(t.Context(), drafts.Event{Type: drafts.DraftsChanged, UserID: ada}); err == nil {
		t.Error("an event outside a transaction was taken; it would go out with no change")
	}
}
