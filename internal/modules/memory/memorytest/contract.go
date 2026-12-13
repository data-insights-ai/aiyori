// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memorytest

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// StoreContract is what every memory.Store holds: this package's fake in
// its unit test and the postgres store in its integration test, so the
// fake cannot drift from the real store. open returns an empty store.
func StoreContract(t *testing.T, open func(t *testing.T) memory.Store) {
	t.Run("an entry stored in full, changed in part, deleted", func(t *testing.T) { entryStored(t, open(t)) })
	t.Run("a channel's entries by id, counted, remembered newest first", func(t *testing.T) { entriesListed(t, open(t)) })
	t.Run("follow-ups by their owner's time, confirmed and open only", func(t *testing.T) { followUps(t, open(t)) })
	t.Run("a note is its person's only, changed in its text", func(t *testing.T) { notesKept(t, open(t)) })
	t.Run("a person's export and erasure", func(t *testing.T) { personErased(t, open(t)) })
	t.Run("a deleted message and a visitor's erasure", func(t *testing.T) { messagesForgotten(t, open(t)) })
	t.Run("expiry by the message's time, without what a hold keeps", func(t *testing.T) { expired(t, open(t)) })
	t.Run("events, notices and the holds lock only in a transaction, which keeps nothing when it fails", func(t *testing.T) {
		transactions(t, open(t))
	})
}

// day is the fixed time the contract's entries are written around, as
// the database keeps times: microseconds, UTC.
var day = time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)

// newEntry is a proposed decision in channel, of a message written at.
func newEntry(channel uuid.UUID, at time.Time) memory.Entry {
	return memory.Entry{
		ID: uuid.NewV7(), ChannelID: channel, Kind: memory.KindDecision, State: memory.StateProposed, Text: "Ship it",
		MessageID: uuid.NewV7(), MessageAt: at, ProposedBy: uuid.NewV7(), CreatedAt: at.Add(time.Minute), UpdatedAt: at.Add(time.Minute),
	}
}

// confirmed is e confirmed by a person at its creation.
func confirmed(e memory.Entry) memory.Entry {
	e.State, e.ConfirmedBy, e.ConfirmedAt = memory.StateConfirmed, uuid.NewV7(), e.CreatedAt
	return e
}

// actionItem is a confirmed action item of owner, due at due, in channel.
func actionItem(channel, owner uuid.UUID, due time.Time) memory.Entry {
	e := confirmed(newEntry(channel, day))
	e.Kind, e.OwnerID, e.DueAt, e.ReminderID = memory.KindActionItem, owner, due, uuid.NewV7()
	return e
}

func insert(t *testing.T, s memory.Store, es ...memory.Entry) {
	t.Helper()
	for _, e := range es {
		if err := s.InsertEntry(t.Context(), e); err != nil {
			t.Fatal(err)
		}
	}
}

// utc is e with its times in UTC, to compare with ==.
func utc(e memory.Entry) memory.Entry {
	for _, at := range []*time.Time{&e.MessageAt, &e.DueAt, &e.ConfirmedAt, &e.ClosedAt, &e.CreatedAt, &e.UpdatedAt} {
		*at = at.UTC()
	}
	return e
}

func ids(es []memory.Entry) []uuid.UUID {
	out := make([]uuid.UUID, len(es))
	for i, e := range es {
		out[i] = e.ID
	}
	return out
}

// sortedIDs are the ids of es by id, for an answer in no order.
func sortedIDs(es ...memory.Entry) []uuid.UUID {
	return slices.SortedFunc(slices.Values(ids(es)), uuid.UUID.Compare)
}

func entryStored(t *testing.T, s memory.Store) {
	ctx := t.Context()
	e := newEntry(uuid.NewV7(), day)
	e.Kind, e.OwnerID, e.DueAt, e.RequestedBy = memory.KindActionItem, uuid.NewV7(), day.Add(48*time.Hour), uuid.NewV7()
	insert(t, s, e)
	if got, err := s.Entry(ctx, e.ID); err != nil || utc(got) != e {
		t.Errorf("read back: %+v, %v; want %+v", got, err, e)
	}
	if err := s.InsertEntry(ctx, e); err == nil {
		t.Error("a second entry of one id was stored")
	}
	if _, err := s.Entry(ctx, uuid.NewV7()); !errors.Is(err, memory.ErrNotFound) {
		t.Errorf("an entry of none: %v", err)
	}
	change := e
	change.ChannelID, change.Kind, change.MessageID, change.MessageAt = uuid.NewV7(), memory.KindQuestion, uuid.NewV7(), day.Add(time.Hour)
	change.ProposedBy, change.RequestedBy, change.CreatedAt = uuid.NewV7(), uuid.UUID{}, day.Add(time.Hour)
	change.State, change.Text = memory.StateConfirmed, "Ship it Friday"
	change.OwnerID, change.DueAt, change.ReminderID = uuid.NewV7(), day.Add(72*time.Hour), uuid.NewV7()
	change.ConfirmedBy, change.ConfirmedAt, change.ClosedAt, change.UpdatedAt = uuid.NewV7(), day.Add(2*time.Hour), day.Add(3*time.Hour), day.Add(3*time.Hour)
	err := s.InTx(ctx, func(ctx context.Context, tx memory.Store) error {
		if _, err := tx.EntryForUpdate(ctx, e.ID); err != nil {
			return err
		}
		return tx.UpdateEntry(ctx, change)
	})
	if err != nil {
		t.Fatal(err)
	}
	want := change
	want.ChannelID, want.Kind, want.MessageID, want.MessageAt, want.ProposedBy, want.RequestedBy, want.CreatedAt =
		e.ChannelID, e.Kind, e.MessageID, e.MessageAt, e.ProposedBy, e.RequestedBy, e.CreatedAt
	if got, err := s.Entry(ctx, e.ID); err != nil || utc(got) != want {
		t.Errorf("after the change: %+v, %v; want %+v", got, err, want)
	}
	if err := s.UpdateEntry(ctx, newEntry(e.ChannelID, day)); !errors.Is(err, memory.ErrNotFound) {
		t.Errorf("a change of none: %v", err)
	}
	if _, err := s.EntryForUpdate(ctx, uuid.NewV7()); !errors.Is(err, memory.ErrNotFound) {
		t.Errorf("a lock of none: %v", err)
	}
	if err := s.DeleteEntry(ctx, e.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Entry(ctx, e.ID); !errors.Is(err, memory.ErrNotFound) {
		t.Errorf("a deleted entry: %v", err)
	}
	if err := s.DeleteEntry(ctx, e.ID); err != nil {
		t.Errorf("a second deletion: %v", err)
	}
}

func entriesListed(t *testing.T, s memory.Store) {
	ctx := t.Context()
	general, random := uuid.NewV7(), uuid.NewV7()
	proposal, decision := newEntry(general, day), confirmed(newEntry(general, day))
	item, done := actionItem(general, uuid.NewV7(), day.Add(time.Hour)), actionItem(general, uuid.NewV7(), day.Add(time.Hour))
	done.ClosedAt = day.Add(time.Hour)
	elsewhere := confirmed(newEntry(random, day))
	insert(t, s, done, elsewhere, item, decision, proposal)
	if got, err := s.EntriesOf(ctx, general, memory.Filter{}, uuid.UUID{}, 10); err != nil || !slices.Equal(ids(got), sortedIDs(proposal, decision, item, done)) {
		t.Errorf("general's, by id: %v, %v", ids(got), err)
	}
	first := sortedIDs(proposal, decision, item, done)
	if got, _ := s.EntriesOf(ctx, general, memory.Filter{}, first[1], 1); !slices.Equal(ids(got), first[2:3]) {
		t.Errorf("one behind the second: %v", ids(got))
	}
	got, _ := s.EntriesOf(ctx, general, memory.Filter{State: memory.StateConfirmed}, uuid.UUID{}, 10)
	if !slices.Equal(ids(got), sortedIDs(decision, item, done)) {
		t.Errorf("the confirmed: %v", ids(got))
	}
	got, _ = s.EntriesOf(ctx, general, memory.Filter{State: memory.StateConfirmed, Kind: memory.KindActionItem}, uuid.UUID{}, 10)
	if !slices.Equal(ids(got), sortedIDs(item, done)) {
		t.Errorf("the confirmed action items: %v", ids(got))
	}
	if all, proposed, err := s.CountEntries(ctx, general); err != nil || all != 4 || proposed != 1 {
		t.Errorf("general's count: %d, %d, %v", all, proposed, err)
	}
	if all, proposed, _ := s.CountEntries(ctx, uuid.NewV7()); all != 0 || proposed != 0 {
		t.Errorf("an empty channel's count: %d, %d", all, proposed)
	}
	want := sortedIDs(decision, item)
	slices.Reverse(want)
	if got, err := s.Remembered(ctx, general, 10); err != nil || !slices.Equal(ids(got), want) {
		t.Errorf("remembered, newest first: %v, %v", ids(got), err)
	}
	if got, _ := s.Remembered(ctx, general, 1); !slices.Equal(ids(got), want[:1]) {
		t.Errorf("the newest remembered: %v", ids(got))
	}
}

func followUps(t *testing.T, s memory.Store) {
	ctx := t.Context()
	general := uuid.NewV7()
	from, to := day.Add(time.Hour), day.Add(2*time.Hour)
	due, late := actionItem(general, uuid.NewV7(), from), actionItem(general, uuid.NewV7(), to)
	early := actionItem(general, uuid.NewV7(), from.Add(-time.Microsecond))
	done, unowned, elsewhere := actionItem(general, uuid.NewV7(), from), actionItem(general, uuid.UUID{}, from), actionItem(uuid.NewV7(), uuid.NewV7(), from)
	done.ClosedAt, unowned.ReminderID = from, uuid.UUID{}
	proposed := newEntry(general, day)
	proposed.Kind, proposed.OwnerID, proposed.DueAt = memory.KindActionItem, uuid.NewV7(), from
	second := actionItem(general, uuid.NewV7(), to.Add(-time.Microsecond))
	question := confirmed(newEntry(general, day))
	question.Kind, question.OwnerID, question.ConfirmedAt = memory.KindQuestion, uuid.NewV7(), from
	insert(t, s, second, question, due, early, late, done, unowned, elsewhere, proposed)
	if got, err := s.FollowUpsDue(ctx, general, memory.KindActionItem, from, to, 10); err != nil || !slices.Equal(ids(got), sortedIDs(due, second)) {
		t.Errorf("the action items due in the hour: %v, %v", ids(got), err)
	}
	if got, _ := s.FollowUpsDue(ctx, general, memory.KindActionItem, from, to, 1); !slices.Equal(ids(got), sortedIDs(due, second)[:1]) {
		t.Errorf("the first due: %v", ids(got))
	}
	if got, _ := s.FollowUpsDue(ctx, general, memory.KindQuestion, from, to, 10); !slices.Equal(ids(got), ids([]memory.Entry{question})) {
		t.Errorf("the questions confirmed in the hour: %v", ids(got))
	}
}

func personErased(t *testing.T, s memory.Store) {
	ctx := t.Context()
	ada, bob := uuid.NewV7(), uuid.NewV7()
	owned, proposed, requested, confirmedBy, others := actionItem(uuid.NewV7(), ada, day), newEntry(uuid.NewV7(), day),
		newEntry(uuid.NewV7(), day), confirmed(newEntry(uuid.NewV7(), day)), actionItem(uuid.NewV7(), bob, day)
	proposed.ProposedBy, requested.RequestedBy, confirmedBy.ConfirmedBy = ada, ada, ada
	insert(t, s, others, confirmedBy, requested, proposed, owned)
	note := memory.Note{ID: uuid.NewV7(), UserID: ada, AssistantID: uuid.NewV7(), Text: "Be brief", CreatedAt: day, UpdatedAt: day}
	bobs := note
	bobs.ID, bobs.UserID = uuid.NewV7(), bob
	for _, n := range []memory.Note{note, bobs} {
		if err := s.InsertNote(ctx, n); err != nil {
			t.Fatal(err)
		}
	}
	data, err := s.PersonalData(ctx, ada)
	if err != nil || len(data.Notes) != 1 || data.Notes[0].ID != note.ID || !slices.Equal(ids(data.Entries), sortedIDs(owned, proposed, requested, confirmedBy)) {
		t.Errorf("ada's data, entries by id: %+v, %v", data, err)
	}
	if err := s.ErasePerson(ctx, ada); err != nil {
		t.Fatal(err)
	}
	if data, _ := s.PersonalData(ctx, ada); len(data.Notes) != 0 || len(data.Entries) != 0 {
		t.Errorf("ada's data after her erasure: %+v", data)
	}
	got, _ := s.Entry(ctx, owned.ID)
	if got.OwnerID != (uuid.UUID{}) || got.ReminderID != (uuid.UUID{}) || !got.DueAt.Equal(owned.DueAt) || got.Text != owned.Text {
		t.Errorf("her action item, without its owner and reminder: %+v", got)
	}
	if got, _ := s.Entry(ctx, others.ID); got.OwnerID != bob || got.ReminderID != others.ReminderID {
		t.Errorf("bob's action item: %+v", got)
	}
	if data, _ := s.PersonalData(ctx, bob); len(data.Notes) != 1 || len(data.Entries) != 1 {
		t.Errorf("bob's data after ada's erasure: %+v", data)
	}
}

func messagesForgotten(t *testing.T, s memory.Store) {
	ctx := t.Context()
	proposal, kept, other := newEntry(uuid.NewV7(), day), confirmed(newEntry(uuid.NewV7(), day)), confirmed(newEntry(uuid.NewV7(), day))
	kept.MessageID = proposal.MessageID
	insert(t, s, proposal, kept, other)
	at := day.Add(time.Hour)
	dropped, unlinked, err := s.ForgetMessage(ctx, proposal.MessageID, at)
	if err != nil || !slices.Equal(ids(dropped), ids([]memory.Entry{proposal})) || len(unlinked) != 1 || unlinked[0].ID != kept.ID ||
		unlinked[0].MessageID != (uuid.UUID{}) || !unlinked[0].UpdatedAt.Equal(at) {
		t.Errorf("forgotten: %+v, %+v, %v", dropped, unlinked, err)
	}
	if _, err := s.Entry(ctx, proposal.ID); !errors.Is(err, memory.ErrNotFound) {
		t.Errorf("the message's proposal: %v", err)
	}
	if got, _ := s.Entry(ctx, kept.ID); got.MessageID != (uuid.UUID{}) || !got.UpdatedAt.Equal(at) || got.Text != kept.Text {
		t.Errorf("the confirmed entry, unlinked: %+v", got)
	}
	if got, _ := s.Entry(ctx, other.ID); got.MessageID != other.MessageID {
		t.Errorf("another message's entry: %+v", got)
	}
	visited(t, s)
}

// visited checks a demo visitor's erasure: what it proposed or had
// proposed, what its messages and channels hold, and nothing else.
func visited(t *testing.T, s memory.Store) {
	ctx := t.Context()
	visitor, its := uuid.NewV7(), uuid.NewV7()
	byIt, forIt, ofItsMessage, inItsChannel, confirmedByIt, unlinked := newEntry(uuid.NewV7(), day), newEntry(uuid.NewV7(), day),
		newEntry(uuid.NewV7(), day), newEntry(its, day), confirmed(newEntry(uuid.NewV7(), day)), confirmed(newEntry(uuid.NewV7(), day))
	byIt.ProposedBy, forIt.RequestedBy, confirmedByIt.ConfirmedBy, unlinked.MessageID = visitor, visitor, visitor, uuid.UUID{}
	insert(t, s, byIt, forIt, ofItsMessage, inItsChannel, confirmedByIt, unlinked)
	got, err := s.DeleteVisitorEntries(ctx, visitor, []uuid.UUID{ofItsMessage.MessageID}, []uuid.UUID{its})
	if err != nil || !slices.Equal(sortedIDs(got...), sortedIDs(byIt, forIt, ofItsMessage, inItsChannel)) {
		t.Errorf("the visitor's entries: %v, %v", ids(got), err)
	}
	for _, e := range []memory.Entry{confirmedByIt, unlinked} {
		if _, err := s.Entry(ctx, e.ID); err != nil {
			t.Errorf("an entry the visitor only confirmed, or of no message: %v", err)
		}
	}
	if got, err := s.DeleteVisitorEntries(ctx, uuid.NewV7(), nil, nil); err != nil || len(got) != 0 {
		t.Errorf("of nothing: %v, %v", ids(got), err)
	}
}

func expired(t *testing.T, s memory.Store) {
	ctx := t.Context()
	general := uuid.NewV7()
	oldest, older, held, unchecked, recent := newEntry(general, day.Add(-3*time.Hour)), newEntry(general, day.Add(-2*time.Hour)),
		newEntry(general, day.Add(-time.Hour)), newEntry(general, day.Add(-time.Hour)), newEntry(general, day.Add(time.Hour))
	unlinked, elsewhere := confirmed(newEntry(general, day.Add(-time.Hour))), newEntry(uuid.NewV7(), day.Add(-time.Hour))
	unlinked.MessageID, held.MessageID = uuid.UUID{}, older.MessageID
	insert(t, s, recent, unchecked, held, older, oldest, unlinked, elsewhere)
	cut := memory.Expiry{Before: day, Channel: general}
	messages, err := s.ExpiringMessages(ctx, cut)
	slices.SortFunc(messages, uuid.UUID.Compare)
	want := slices.SortedFunc(slices.Values([]uuid.UUID{oldest.MessageID, older.MessageID, unchecked.MessageID}), uuid.UUID.Compare)
	if err != nil || !slices.Equal(messages, want) {
		t.Errorf("general's expiring messages, once each: %v, %v", messages, err)
	}
	if messages, _ := s.ExpiringMessages(ctx, memory.Expiry{Before: day}); len(messages) != 4 {
		t.Errorf("every channel's expiring messages: %v", messages)
	}
	check := memory.HeldCheck{Checked: []uuid.UUID{oldest.MessageID, older.MessageID}, Keep: []uuid.UUID{older.MessageID}}
	if got, err := s.ExpireEntries(ctx, cut, check, 1); err != nil || !slices.Equal(ids(got), ids([]memory.Entry{oldest})) {
		t.Errorf("the earliest message's first: %v, %v", ids(got), err)
	}
	if got, err := s.ExpireEntries(ctx, cut, check, 10); err != nil || !slices.Equal(ids(got), ids([]memory.Entry{unlinked})) {
		t.Errorf("then only the unlinked, not held, unchecked, recent or elsewhere: %v, %v", ids(got), err)
	}
	if got, err := s.ExpireEntries(ctx, memory.Expiry{Before: day}, memory.HeldCheck{Checked: []uuid.UUID{elsewhere.MessageID}}, 10); err != nil ||
		!slices.Equal(ids(got), ids([]memory.Entry{elsewhere})) {
		t.Errorf("in every channel, of a nil keep: %v, %v", ids(got), err)
	}
	for _, e := range []memory.Entry{older, held, unchecked, recent} {
		if _, err := s.Entry(ctx, e.ID); err != nil {
			t.Errorf("an entry that stays: %v", err)
		}
	}
}

func transactions(t *testing.T, s memory.Store) {
	ctx := t.Context()
	e := newEntry(uuid.NewV7(), day)
	n := memory.Note{ID: uuid.NewV7(), UserID: uuid.NewV7(), AssistantID: uuid.NewV7(), Text: "Be brief", CreatedAt: day, UpdatedAt: day}
	event := memory.Event{Type: memory.EntriesChanged, ChannelID: e.ChannelID, EntryID: e.ID}
	notice := notify.Gone{UserID: n.UserID, RequestID: uuid.NewV7()}
	if err := s.Emit(ctx, event); err == nil {
		t.Error("an event outside a transaction was taken; it would go out with no change")
	}
	if err := s.Notify(ctx, notice); err == nil {
		t.Error("a notice outside a transaction was taken")
	}
	if err := s.LockHolds(ctx); err == nil {
		t.Error("the holds lock outside a transaction was taken; it would end at once")
	}
	boom := errors.New("boom")
	err := s.InTx(ctx, func(ctx context.Context, tx memory.Store) error {
		for _, step := range []func() error{
			func() error { return tx.LockHolds(ctx) },
			func() error { return tx.InsertEntry(ctx, e) },
			func() error { return tx.InsertNote(ctx, n) },
			func() error { return tx.Emit(ctx, event) },
			func() error { return tx.Notify(ctx, notice) },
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
	if _, err := s.Entry(ctx, e.ID); !errors.Is(err, memory.ErrNotFound) {
		t.Errorf("the failed transaction's entry: %v", err)
	}
	if _, err := s.Note(ctx, n.UserID, n.ID); !errors.Is(err, memory.ErrNotFound) {
		t.Errorf("the failed transaction's note: %v", err)
	}
}
