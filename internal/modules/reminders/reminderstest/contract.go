// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reminderstest

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// StoreContract is what every reminders.Store holds: this package's fake
// in its unit test and the postgres store in its integration test, so the
// fake cannot drift from the real store. open returns an empty store
// whose clock is the wall clock.
func StoreContract(t *testing.T, open func(t *testing.T) reminders.Store) {
	t.Run("stored in full, read by its owner only, changed in part", func(t *testing.T) { stored(t, open(t)) })
	t.Run("due by the store's clock, once and earliest first", func(t *testing.T) { falling(t, open(t)) })
	t.Run("the list, the counts, the export and the erasure", func(t *testing.T) { listed(t, open(t)) })
	t.Run("events and notices only in a transaction, which keeps nothing when it fails", func(t *testing.T) { transactions(t, open(t)) })
}

// newReminder is user's reminder at remindAt, about a message in channel
// unless that is zero, as the database keeps times: microseconds, UTC.
func newReminder(user, channel uuid.UUID, remindAt time.Time) reminders.Reminder {
	r := reminders.Reminder{
		ID: uuid.NewV7(), UserID: user, Text: "look", RemindAt: remindAt.UTC().Truncate(time.Microsecond),
		CreatedAt: time.Now().UTC().Truncate(time.Microsecond),
	}
	if channel != (uuid.UUID{}) {
		r.ChannelID, r.MessageID = channel, uuid.NewV7()
	}
	return r
}

func insert(t *testing.T, s reminders.Store, rs ...reminders.Reminder) {
	t.Helper()
	for _, r := range rs {
		if err := s.InsertReminder(t.Context(), r); err != nil {
			t.Fatal(err)
		}
	}
}

func stored(t *testing.T, s reminders.Store) {
	ctx := t.Context()
	r := newReminder(uuid.NewV7(), uuid.NewV7(), time.Now().Add(time.Hour))
	r.SetBy, r.ForItem, r.DueAt = uuid.NewV7(), true, r.RemindAt
	insert(t, s, r)
	got, err := s.Reminder(ctx, r.UserID, r.ID)
	if err != nil || got.ChannelID != r.ChannelID || got.MessageID != r.MessageID || got.Text != "look" || !got.RemindAt.Equal(r.RemindAt) ||
		got.Due() || !got.CreatedAt.Equal(r.CreatedAt) || got.SetBy != r.SetBy || !got.ForItem {
		t.Errorf("a new one waits: %+v, %v", got, err)
	}
	if _, err := s.Reminder(ctx, uuid.NewV7(), r.ID); !errors.Is(err, reminders.ErrNotFound) {
		t.Errorf("another person's: %v", err)
	}
	if err := s.InsertReminder(ctx, reminders.Reminder{ID: uuid.NewV7(), UserID: r.UserID, RemindAt: r.RemindAt, CreatedAt: r.CreatedAt}); err == nil {
		t.Error("a reminder of no message and no text was stored")
	}
	change := r
	change.UserID, change.ChannelID, change.MessageID, change.SetBy, change.ForItem = uuid.NewV7(), uuid.UUID{}, uuid.UUID{}, uuid.UUID{}, false
	change.Text, change.RemindAt, change.DueAt = "changed", r.RemindAt.Add(time.Hour), r.RemindAt
	err = s.InTx(ctx, func(ctx context.Context, tx reminders.Store) error {
		if _, err := tx.ReminderForUpdate(ctx, r.UserID, r.ID); err != nil {
			return err
		}
		return tx.UpdateReminder(ctx, change)
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err = s.Reminder(ctx, r.UserID, r.ID)
	if err != nil || got.Text != "changed" || !got.RemindAt.Equal(change.RemindAt) || !got.DueAt.Equal(change.DueAt) ||
		got.ChannelID != r.ChannelID || got.MessageID != r.MessageID || got.SetBy != r.SetBy || !got.ForItem {
		t.Errorf("after the change: %+v, %v", got, err)
	}
	if err := s.UpdateReminder(ctx, newReminder(r.UserID, uuid.UUID{}, r.RemindAt)); !errors.Is(err, reminders.ErrNotFound) {
		t.Errorf("a change of none: %v", err)
	}
	if err := s.DeleteReminder(ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reminder(ctx, r.UserID, r.ID); !errors.Is(err, reminders.ErrNotFound) {
		t.Errorf("a deleted one: %v", err)
	}
}

func falling(t *testing.T, s reminders.Store) {
	ctx := t.Context()
	ada := uuid.NewV7()
	past := time.Now().Add(-time.Hour)
	second, first, third, later := newReminder(ada, uuid.UUID{}, past.Add(time.Minute)), newReminder(ada, uuid.UUID{}, past),
		newReminder(ada, uuid.UUID{}, past.Add(2*time.Minute)), newReminder(ada, uuid.UUID{}, time.Now().Add(time.Hour))
	insert(t, s, second, first, third, later)
	due, err := s.MarkRemindersDue(ctx, 2)
	ids := func(rs []reminders.Reminder) []uuid.UUID {
		return slices.SortedFunc(func(yield func(uuid.UUID) bool) {
			for _, r := range rs {
				if !yield(r.ID) {
					return
				}
			}
		}, uuid.UUID.Compare)
	}
	if err != nil || !slices.Equal(ids(due), ids([]reminders.Reminder{first, second})) {
		t.Fatalf("the two earliest: %+v, %v", due, err)
	}
	for _, r := range due {
		if !r.Due() || r.DueAt.Before(time.Now().Add(-time.Hour)) || r.Text != "look" {
			t.Errorf("marked due now: %+v", r)
		}
	}
	if rest, _ := s.MarkRemindersDue(ctx, 10); len(rest) != 1 || rest[0].ID != third.ID {
		t.Errorf("the rest, once: %+v", rest)
	}
	if none, _ := s.MarkRemindersDue(ctx, 10); len(none) != 0 {
		t.Errorf("marked again: %+v", none)
	}
	if got, _ := s.Reminder(ctx, ada, first.ID); !got.Due() {
		t.Errorf("not stored as due: %+v", got)
	}
}

func listed(t *testing.T, s reminders.Store) {
	ctx := t.Context()
	ada, bob, bot, general, random := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	soon := time.Now().Add(time.Hour)
	text, inGeneral := newReminder(ada, uuid.UUID{}, soon), newReminder(ada, general, soon.Add(time.Minute))
	inRandom := newReminder(ada, random, soon.Add(2*time.Minute))
	inRandom.ForItem, inGeneral.SetBy, text.SetBy = true, bot, bot
	insert(t, s, inRandom, text, inGeneral, newReminder(bob, general, soon))
	dueGeneral := inGeneral
	dueGeneral.DueAt = soon
	if err := s.UpdateReminder(ctx, dueGeneral); err != nil {
		t.Fatal(err)
	}
	list, err := s.RemindersOf(ctx, module.Listing{UserID: ada, Limit: 2}, nil)
	if err != nil || len(list) != 2 || list[0].ID != text.ID || list[1].ID != inGeneral.ID {
		t.Errorf("ada's first page, by time: %+v, %v", list, err)
	}
	page, _ := s.RemindersOf(ctx, module.Listing{UserID: ada, After: &module.Key{At: inGeneral.RemindAt, ID: inGeneral.ID}, Limit: 10}, nil)
	if len(page) != 1 || page[0].ID != inRandom.ID {
		t.Errorf("behind the second: %+v", page)
	}
	due, waiting := true, false
	if list, _ := s.RemindersOf(ctx, module.Listing{UserID: ada, Limit: 10}, &due); len(list) != 1 || list[0].ID != inGeneral.ID {
		t.Errorf("the due ones: %+v", list)
	}
	if list, _ := s.RemindersOf(ctx, module.Listing{UserID: ada, Limit: 10}, &waiting); len(list) != 2 {
		t.Errorf("those waiting: %+v", list)
	}
	if list, _ := s.RemindersOf(ctx, module.Listing{UserID: ada, Channels: []uuid.UUID{random}, Limit: 10}, nil); len(list) != 1 || list[0].ID != inRandom.ID {
		t.Errorf("within random, without the text one: %+v", list)
	}
	counts(t, s, ada, bot, general)
	all, err := s.AllOf(ctx, ada)
	if err != nil || len(all) != 3 || !slices.IsSortedFunc(all, func(a, b reminders.Reminder) int { return a.ID.Compare(b.ID) }) {
		t.Errorf("ada's export, by id: %+v, %v", all, err)
	}
	if err := s.ErasePerson(ctx, ada); err != nil {
		t.Fatal(err)
	}
	if all, _ := s.AllOf(ctx, ada); len(all) != 0 {
		t.Errorf("ada's after her erasure: %+v", all)
	}
	if all, _ := s.AllOf(ctx, bob); len(all) != 1 {
		t.Errorf("bob's after ada's erasure: %+v", all)
	}
}

// counts checks what listed stored: of ada's three, one for an item, two
// set by bot, one of them due in general.
func counts(t *testing.T, s reminders.Store, ada, bot, general uuid.UUID) {
	t.Helper()
	ctx := t.Context()
	if n, err := s.CountReminders(ctx, ada); err != nil || n != 2 {
		t.Errorf("ada's own: %d, %v", n, err)
	}
	if n, err := s.CountItemReminders(ctx, ada); err != nil || n != 1 {
		t.Errorf("ada's for items: %d, %v", n, err)
	}
	if n, err := s.CountRemindersSetBy(ctx, bot); err != nil || n != 1 {
		t.Errorf("pending, set by the assistant: %d, %v", n, err)
	}
	if n, err := s.CountDue(ctx, ada, nil); err != nil || n != 1 {
		t.Errorf("ada's due: %d, %v", n, err)
	}
	if n, _ := s.CountDue(ctx, ada, []uuid.UUID{uuid.NewV7()}); n != 0 {
		t.Errorf("ada's due in another channel: %d", n)
	}
	if n, _ := s.CountDue(ctx, ada, []uuid.UUID{general}); n != 1 {
		t.Errorf("ada's due in general: %d", n)
	}
}

func transactions(t *testing.T, s reminders.Store) {
	ctx := t.Context()
	r := newReminder(uuid.NewV7(), uuid.UUID{}, time.Now().Add(time.Hour))
	event := reminders.Event{Type: reminders.RemindersChanged, UserID: r.UserID}
	notice := notify.Gone{UserID: r.UserID, RequestID: uuid.NewV7()}
	if err := s.Emit(ctx, event); err == nil {
		t.Error("an event outside a transaction was taken; it would go out with no change")
	}
	if err := s.Notify(ctx, notice); err == nil {
		t.Error("a notice outside a transaction was taken")
	}
	boom := errors.New("boom")
	err := s.InTx(ctx, func(ctx context.Context, tx reminders.Store) error {
		if err := tx.InsertReminder(ctx, r); err != nil {
			return err
		}
		if err := tx.Emit(ctx, event); err != nil {
			return err
		}
		if err := tx.Notify(ctx, notice); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("the transaction: %v", err)
	}
	if _, err := s.Reminder(ctx, r.UserID, r.ID); !errors.Is(err, reminders.ErrNotFound) {
		t.Errorf("the failed transaction's reminder: %v", err)
	}
}
