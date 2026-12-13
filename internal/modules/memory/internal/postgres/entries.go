// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/internal/postgres/gen"
)

// InsertEntry implements memory.Store.
func (s *Store) InsertEntry(ctx context.Context, e memory.Entry) error {
	return s.q(ctx).InsertEntry(ctx, gen.InsertEntryParams{
		ID: e.ID, ChannelID: e.ChannelID, Kind: string(e.Kind), State: string(e.State), Text: e.Text, MessageID: idPtr(e.MessageID), MessageAt: e.MessageAt,
		OwnerID: idPtr(e.OwnerID), DueAt: timePtr(e.DueAt), ReminderID: idPtr(e.ReminderID), ProposedBy: idPtr(e.ProposedBy),
		RequestedBy: idPtr(e.RequestedBy), ConfirmedBy: idPtr(e.ConfirmedBy), ConfirmedAt: timePtr(e.ConfirmedAt),
		ClosedAt: timePtr(e.ClosedAt), CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt,
	})
}

// Entry implements memory.Store.
func (s *Store) Entry(ctx context.Context, id uuid.UUID) (memory.Entry, error) {
	row, err := s.q(ctx).Entry(ctx, id)
	return entryOf(row), mapErr(err)
}

// EntryForUpdate implements memory.Store.
func (s *Store) EntryForUpdate(ctx context.Context, id uuid.UUID) (memory.Entry, error) {
	row, err := s.q(ctx).EntryForUpdate(ctx, id)
	return entryOf(row), mapErr(err)
}

// UpdateEntry implements memory.Store.
func (s *Store) UpdateEntry(ctx context.Context, e memory.Entry) error {
	return one(s.q(ctx).UpdateEntry(ctx, gen.UpdateEntryParams{
		ID: e.ID, State: string(e.State), Text: e.Text, OwnerID: idPtr(e.OwnerID), DueAt: timePtr(e.DueAt),
		ReminderID: idPtr(e.ReminderID), ConfirmedBy: idPtr(e.ConfirmedBy), ConfirmedAt: timePtr(e.ConfirmedAt),
		ClosedAt: timePtr(e.ClosedAt), UpdatedAt: e.UpdatedAt,
	}))
}

// DeleteEntry implements memory.Store.
func (s *Store) DeleteEntry(ctx context.Context, id uuid.UUID) error {
	return s.q(ctx).DeleteEntry(ctx, id)
}

// EntriesOf implements memory.Store.
func (s *Store) EntriesOf(ctx context.Context, channelID uuid.UUID, f memory.Filter, after uuid.UUID, limit int) ([]memory.Entry, error) {
	rows, err := s.q(ctx).EntriesOf(ctx, gen.EntriesOfParams{
		ChannelID: channelID, After: after, State: string(f.State), Kind: string(f.Kind), RowLimit: limit32(limit),
	})
	return entriesOf(rows), err
}

// CountEntries implements memory.Store.
func (s *Store) CountEntries(ctx context.Context, channelID uuid.UUID) (all, proposed int, err error) {
	row, err := s.q(ctx).CountEntries(ctx, channelID)
	return int(row.AllEntries), int(row.Proposed), err
}

// Remembered implements memory.Store.
func (s *Store) Remembered(ctx context.Context, channelID uuid.UUID, limit int) ([]memory.Entry, error) {
	rows, err := s.q(ctx).Remembered(ctx, gen.RememberedParams{ChannelID: channelID, Limit: limit32(limit)})
	return entriesOf(rows), err
}

// FollowUpsDue implements memory.Store.
func (s *Store) FollowUpsDue(ctx context.Context, channelID uuid.UUID, kind memory.Kind, from, to time.Time, limit int) ([]memory.Entry, error) {
	rows, err := s.q(ctx).FollowUpsDue(ctx, gen.FollowUpsDueParams{ChannelID: channelID, Kind: string(kind), FromAt: from, ToAt: to, Lim: limit32(limit)})
	return entriesOf(rows), err
}

// ExpireEntries implements memory.Store.
func (s *Store) ExpireEntries(ctx context.Context, e memory.Expiry, held memory.HeldCheck, limit int) ([]memory.Entry, error) {
	keep, checked := held.Keep, held.Checked
	if keep == nil {
		keep = []uuid.UUID{} // ANY of NULL holds for no row
	}
	if checked == nil {
		checked = []uuid.UUID{}
	}
	rows, err := s.q(ctx).ExpireEntries(ctx, gen.ExpireEntriesParams{
		Before: e.Before, InChannel: idPtr(e.Channel), Keep: keep, Checked: checked, RowLimit: limit32(limit),
	})
	return entriesOf(rows), err
}

func entriesOf(rows []gen.MemoryEntry) []memory.Entry {
	out := make([]memory.Entry, len(rows))
	for i, r := range rows {
		out[i] = entryOf(r)
	}
	return out
}

func entryOf(r gen.MemoryEntry) memory.Entry {
	return memory.Entry{
		ID: r.ID, ChannelID: r.ChannelID, Kind: memory.Kind(r.Kind), State: memory.State(r.State), Text: r.Text,
		MessageID: maybe.Value(r.MessageID), MessageAt: r.MessageAt,
		OwnerID: maybe.Value(r.OwnerID), DueAt: maybe.Value(r.DueAt), ReminderID: maybe.Value(r.ReminderID),
		ProposedBy: maybe.Value(r.ProposedBy), RequestedBy: maybe.Value(r.RequestedBy), ConfirmedBy: maybe.Value(r.ConfirmedBy),
		ConfirmedAt: maybe.Value(r.ConfirmedAt), ClosedAt: maybe.Value(r.ClosedAt), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

// ForgetMessage implements memory.Store.
func (s *Store) ForgetMessage(ctx context.Context, messageID uuid.UUID, at time.Time) (dropped, unlinked []memory.Entry, err error) {
	gone, err := s.q(ctx).DropProposalsOf(ctx, &messageID)
	if err != nil {
		return nil, nil, err
	}
	kept, err := s.q(ctx).UnlinkMessage(ctx, gen.UnlinkMessageParams{MessageID: &messageID, UpdatedAt: at})
	return entriesOf(gone), entriesOf(kept), err
}

// ExpiringMessages implements memory.Store.
func (s *Store) ExpiringMessages(ctx context.Context, e memory.Expiry) ([]uuid.UUID, error) {
	return s.q(ctx).ExpiringMessages(ctx, gen.ExpiringMessagesParams{Before: e.Before, InChannel: idPtr(e.Channel)})
}

// LockHolds implements memory.Store; in InTx.
func (s *Store) LockHolds(ctx context.Context) error {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return errors.New("memory/postgres: LockHolds outside InTx")
	}
	return s.q(ctx).LockHolds(ctx)
}
