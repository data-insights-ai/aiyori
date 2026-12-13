// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scheduledmessagestest

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"
)

// StoreContract is what every scheduledmessages.Store holds: this
// package's fake in its unit test and the postgres store in its
// integration test, so the fake cannot drift from the real store. open
// returns an empty store whose clock is the wall clock.
func StoreContract(t *testing.T, open func(t *testing.T) scheduledmessages.Store) {
	t.Run("stored in full, read by its owner only", func(t *testing.T) { stored(t, open(t)) })
	t.Run("an update keeps what it was scheduled as", func(t *testing.T) { updated(t, open(t)) })
	t.Run("the list, the counts, the export and the erasure", func(t *testing.T) { listed(t, open(t)) })
	t.Run("the claim: earliest due, leased, retried with its id", func(t *testing.T) { claimed(t, open(t)) })
	t.Run("events only in a transaction, which keeps nothing when it fails", func(t *testing.T) { transactions(t, open(t)) })
	t.Run("proposals: read by owner and account, listed for the owner, erased with either", func(t *testing.T) { proposals(t, open(t)) })
}

// newScheduled is a message of user in channel at sendAt, as the
// database keeps times: microseconds, UTC.
func newScheduled(user, channel uuid.UUID, sendAt time.Time) scheduledmessages.Scheduled {
	created := time.Now().UTC().Truncate(time.Microsecond)
	return scheduledmessages.Scheduled{
		ID: uuid.NewV7(), UserID: user, ChannelID: channel, Markdown: "hello",
		SendAt: sendAt.UTC().Truncate(time.Microsecond), State: scheduledmessages.StateScheduled, CreatedAt: created, UpdatedAt: created,
	}
}

func insert(t *testing.T, s scheduledmessages.Store, ms ...scheduledmessages.Scheduled) {
	t.Helper()
	for _, m := range ms {
		if err := s.InsertScheduled(t.Context(), m); err != nil {
			t.Fatal(err)
		}
	}
}

// fail stores m as failed for why, as only an update can.
func fail(t *testing.T, s scheduledmessages.Store, m scheduledmessages.Scheduled, why scheduledmessages.Failure) {
	t.Helper()
	m.State, m.Failure = scheduledmessages.StateFailed, why
	if err := s.UpdateScheduled(t.Context(), m); err != nil {
		t.Fatal(err)
	}
}

func stored(t *testing.T, s scheduledmessages.Store) {
	ctx := t.Context()
	m := newScheduled(uuid.NewV7(), uuid.NewV7(), time.Now().Add(time.Hour))
	m.KeyID, m.ThreadRootID, m.AlsoInChannel, m.AttachmentIDs = uuid.NewV7(), uuid.NewV7(), true, []uuid.UUID{uuid.NewV7()}
	plain := newScheduled(m.UserID, m.ChannelID, m.SendAt)
	plain.Priority = chat.Priority{Level: chat.PriorityUrgent, RequestAck: true}
	insert(t, s, m, plain)
	got, err := s.Scheduled(ctx, m.UserID, m.ID)
	if err != nil || got.KeyID != m.KeyID || got.Place != m.Place || !got.AlsoInChannel || !slices.Equal(got.AttachmentIDs, m.AttachmentIDs) ||
		got.Markdown != m.Markdown || !got.SendAt.Equal(m.SendAt) || got.State != m.State || !got.CreatedAt.Equal(m.CreatedAt) ||
		got.MessageID != (uuid.UUID{}) || !got.ClaimedUntil.IsZero() {
		t.Errorf("the reply: %+v, %v", got, err)
	}
	if got, err := s.Scheduled(ctx, m.UserID, plain.ID); err != nil || got.Priority != plain.Priority || got.ThreadRootID != (uuid.UUID{}) {
		t.Errorf("the urgent one: %+v, %v", got, err)
	}
	if _, err := s.Scheduled(ctx, uuid.NewV7(), m.ID); !errors.Is(err, scheduledmessages.ErrNotFound) {
		t.Errorf("another person's: %v", err)
	}
	failed := newScheduled(m.UserID, m.ChannelID, m.SendAt)
	failed.State, failed.Failure = scheduledmessages.StateFailed, scheduledmessages.FailureAccessLost
	if err := s.InsertScheduled(ctx, failed); err == nil {
		t.Error("a new message was stored as failed")
	}
	if err := s.DeleteScheduled(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Scheduled(ctx, m.UserID, m.ID); !errors.Is(err, scheduledmessages.ErrNotFound) {
		t.Errorf("a deleted one: %v", err)
	}
}

func updated(t *testing.T, s scheduledmessages.Store) {
	ctx := t.Context()
	m := newScheduled(uuid.NewV7(), uuid.NewV7(), time.Now().Add(time.Hour))
	m.Priority = chat.Priority{Level: chat.PriorityImportant}
	insert(t, s, m)
	change := m
	change.UserID, change.Place = uuid.NewV7(), scheduledmessages.Place{ChannelID: uuid.NewV7()}
	change.Priority, change.CreatedAt = chat.Priority{}, m.CreatedAt.Add(time.Hour)
	change.Markdown, change.SendAt, change.AttachmentIDs = "changed", m.SendAt.Add(time.Hour), []uuid.UUID{uuid.NewV7()}
	change.State, change.Failure, change.MessageID = scheduledmessages.StateFailed, scheduledmessages.FailureAccessLost, uuid.NewV7()
	change.ClaimedUntil, change.UpdatedAt = m.SendAt, m.UpdatedAt.Add(time.Minute)
	err := s.InTx(ctx, func(ctx context.Context, tx scheduledmessages.Store) error {
		if _, err := tx.ScheduledForUpdate(ctx, m.UserID, m.ID); err != nil {
			return err
		}
		return tx.UpdateScheduled(ctx, change)
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Scheduled(ctx, m.UserID, m.ID)
	if err != nil || got.Place != m.Place || got.Priority != m.Priority || !got.CreatedAt.Equal(m.CreatedAt) ||
		got.Markdown != "changed" || !got.SendAt.Equal(change.SendAt) || !slices.Equal(got.AttachmentIDs, change.AttachmentIDs) ||
		got.State != scheduledmessages.StateFailed || got.Failure != scheduledmessages.FailureAccessLost || got.MessageID != change.MessageID ||
		!got.ClaimedUntil.Equal(change.ClaimedUntil) || !got.UpdatedAt.Equal(change.UpdatedAt) {
		t.Errorf("after the update: %+v, %v", got, err)
	}
	unknown := newScheduled(m.UserID, m.ChannelID, m.SendAt)
	if err := s.UpdateScheduled(ctx, unknown); !errors.Is(err, scheduledmessages.ErrNotFound) {
		t.Errorf("an update of none: %v", err)
	}
	if _, err := s.ScheduledForUpdate(ctx, uuid.NewV7(), m.ID); !errors.Is(err, scheduledmessages.ErrNotFound) {
		t.Errorf("another person's for update: %v", err)
	}
}

func listed(t *testing.T, s scheduledmessages.Store) {
	ctx := t.Context()
	ada, bob, general, random := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	soon := time.Now().Add(time.Hour)
	late, early, other := newScheduled(ada, general, soon.Add(time.Hour)), newScheduled(ada, random, soon), newScheduled(ada, general, soon.Add(2*time.Hour))
	insert(t, s, late, early, other, newScheduled(bob, general, soon))
	fail(t, s, other, scheduledmessages.FailureChannelArchived)
	list, err := s.ScheduledOf(ctx, module.Listing{UserID: ada, Limit: 2})
	if err != nil || len(list) != 2 || list[0].ID != early.ID || list[1].ID != late.ID {
		t.Errorf("ada's first page, by send time: %+v, %v", list, err)
	}
	page, err := s.ScheduledOf(ctx, module.Listing{UserID: ada, After: &module.Key{At: late.SendAt, ID: late.ID}, Limit: 10})
	if err != nil || len(page) != 1 || page[0].ID != other.ID {
		t.Errorf("behind the second: %+v, %v", page, err)
	}
	if in, _ := s.ScheduledOf(ctx, module.Listing{UserID: ada, Channels: []uuid.UUID{random}, Limit: 10}); len(in) != 1 || in[0].ID != early.ID {
		t.Errorf("within random: %+v", in)
	}
	if n, err := s.CountScheduled(ctx, ada); err != nil || n != 3 {
		t.Errorf("ada's count: %d, %v", n, err)
	}
	if n, failed, err := s.CountOf(ctx, ada, nil); err != nil || n != 3 || failed != 1 {
		t.Errorf("ada's summary: %d, %d failed, %v", n, failed, err)
	}
	if n, failed, _ := s.CountOf(ctx, ada, []uuid.UUID{random}); n != 1 || failed != 0 {
		t.Errorf("ada's summary within random: %d, %d failed", n, failed)
	}
	all, err := s.AllOf(ctx, ada)
	if err != nil || len(all) != 3 || !slices.IsSortedFunc(all, func(a, b scheduledmessages.Scheduled) int { return a.ID.Compare(b.ID) }) {
		t.Errorf("ada's export, by id: %+v, %v", all, err)
	}
	if err := s.ErasePerson(ctx, ada); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.CountScheduled(ctx, ada); n != 0 {
		t.Errorf("ada's after her erasure: %d", n)
	}
	if n, _ := s.CountScheduled(ctx, bob); n != 1 {
		t.Errorf("bob's after ada's erasure: %d", n)
	}
}

func claimed(t *testing.T, s scheduledmessages.Store) {
	ctx := t.Context()
	ada, channel := uuid.NewV7(), uuid.NewV7()
	past := time.Now().Add(-time.Hour)
	earliest, due, notYet, failed := newScheduled(ada, channel, past), newScheduled(ada, channel, past.Add(time.Minute)),
		newScheduled(ada, channel, time.Now().Add(time.Hour)), newScheduled(ada, channel, past.Add(-time.Minute))
	insert(t, s, due, notYet, failed, earliest)
	fail(t, s, failed, scheduledmessages.FailureAccessLost)
	first := uuid.NewV7()
	m, retry, err := s.ClaimScheduled(ctx, time.Hour, first)
	if err != nil || retry || m.ID != earliest.ID || m.MessageID != first || !m.ClaimedUntil.After(time.Now().Add(30*time.Minute)) {
		t.Fatalf("the earliest due: %+v, %v, %v", m, retry, err)
	}
	// A lease of nothing runs out at once: the next claim is a retry.
	second := uuid.NewV7()
	if m, retry, err := s.ClaimScheduled(ctx, 0, second); err != nil || retry || m.ID != due.ID {
		t.Fatalf("the next due, while the earliest is leased: %+v, %v, %v", m, retry, err)
	}
	again, retry, err := s.ClaimScheduled(ctx, time.Hour, uuid.NewV7())
	if err != nil || !retry || again.ID != due.ID || again.MessageID != second {
		t.Fatalf("the retry: %+v, %v, %v", again, retry, err)
	}
	if m, _, err := s.ClaimScheduled(ctx, time.Hour, uuid.NewV7()); !errors.Is(err, scheduledmessages.ErrNotFound) {
		t.Errorf("none due: %+v, %v", m, err)
	}
}

func transactions(t *testing.T, s scheduledmessages.Store) {
	ctx := t.Context()
	m := newScheduled(uuid.NewV7(), uuid.NewV7(), time.Now().Add(time.Hour))
	event := scheduledmessages.Event{Type: scheduledmessages.ScheduledChanged, UserID: m.UserID}
	if err := s.Emit(ctx, event); err == nil {
		t.Error("an event outside a transaction was taken; it would go out with no change")
	}
	boom := errors.New("boom")
	err := s.InTx(ctx, func(ctx context.Context, tx scheduledmessages.Store) error {
		if err := tx.InsertScheduled(ctx, m); err != nil {
			return err
		}
		if err := tx.Emit(ctx, event); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("the transaction: %v", err)
	}
	if _, err := s.Scheduled(ctx, m.UserID, m.ID); !errors.Is(err, scheduledmessages.ErrNotFound) {
		t.Errorf("the failed transaction's message: %v", err)
	}
}
