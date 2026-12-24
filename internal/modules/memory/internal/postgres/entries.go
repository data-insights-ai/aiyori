// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/internal/postgres/gen"
)

// InsertEntry implements memory.Store.
func (s *Store) InsertEntry(ctx context.Context, e memory.Entry) error {
	foreign, err := foreignJSON(e.Foreign)
	if err != nil {
		return err
	}
	err = s.q(ctx).InsertEntry(ctx, gen.InsertEntryParams{
		ID: e.ID, ChannelID: e.ChannelID, Kind: string(e.Kind), State: string(e.State), Text: e.Text, MessageID: idPtr(e.MessageID), MessageAt: e.MessageAt,
		OwnerID: idPtr(e.OwnerID), DueAt: timePtr(e.DueAt), ReminderID: idPtr(e.ReminderID), ProposedBy: idPtr(e.ProposedBy),
		RequestedBy: idPtr(e.RequestedBy), ConfirmedBy: idPtr(e.ConfirmedBy), ConfirmedAt: timePtr(e.ConfirmedAt),
		ClosedAt: timePtr(e.ClosedAt), CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt,
		ByKind: maybe.Of(string(e.By.Kind)), ByRun: idPtr(e.By.RunID), Acting: e.Acting, ForeignInput: foreign,
	})
	// A fixed id (a closed poll's, a retried job's) another transaction
	// inserted in the meantime: record's insert tries again and finds it.
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.Code == "23505" && pg.ConstraintName == "entries_pkey" {
		return fmt.Errorf("%w: an entry of the id was stored meanwhile", memory.ErrConflict)
	}
	return err
}

// foreignInput is an entry's foreign input as the column keeps it.
type foreignInput struct {
	Value string          `json:"value"`
	From  []foreignOrigin `json:"from,omitempty"`
}

type foreignOrigin struct {
	Kind string `json:"kind"`
	ID   string `json:"id,omitempty"`
}

// foreignJSON is fs as the column keeps it, nil for none.
func foreignJSON(fs []memory.Foreign) ([]byte, error) {
	if len(fs) == 0 {
		return nil, nil
	}
	out := make([]foreignInput, len(fs))
	for i, f := range fs {
		out[i].Value = f.Value
		for _, o := range f.From {
			out[i].From = append(out[i].From, foreignOrigin{Kind: string(o.Kind), ID: o.ID})
		}
	}
	return json.Marshal(out)
}

// foreignOf reads the column; what it cannot read is no foreign input
// named, as the entry stays what its acting says.
func foreignOf(raw []byte) []memory.Foreign {
	var in []foreignInput
	if len(raw) == 0 || json.Unmarshal(raw, &in) != nil {
		return nil
	}
	out := make([]memory.Foreign, len(in))
	for i, f := range in {
		out[i].Value = f.Value
		for _, o := range f.From {
			out[i].From = append(out[i].From, memory.Origin{Kind: memory.OriginKind(o.Kind), ID: o.ID})
		}
	}
	return out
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
	if f.Newest {
		rows, err := s.q(ctx).EntriesOfNewest(ctx, gen.EntriesOfNewestParams{
			ChannelID: channelID, Before: after, State: string(f.State), Kind: string(f.Kind),
			Automation: f.Automation, MessageID: f.MessageID, RowLimit: limit32(limit),
		})
		return entriesOf(rows), err
	}
	rows, err := s.q(ctx).EntriesOf(ctx, gen.EntriesOfParams{
		ChannelID: channelID, After: after, State: string(f.State), Kind: string(f.Kind),
		Automation: f.Automation, MessageID: f.MessageID, RowLimit: limit32(limit),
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

// FindEntries implements memory.Store.
func (s *Store) FindEntries(ctx context.Context, q search.TextQuery) ([]memory.Entry, error) {
	each := make([]string, len(q.Words))
	for i, w := range q.Words {
		each[i] = search.TSQuery([]string{w}, false)
	}
	rows, err := s.q(ctx).FindEntries(ctx, gen.FindEntriesParams{
		Query: search.TSQuery(q.Words, q.Any), Queries: each, ByRank: q.ByRank,
		ChannelIds: q.ChannelIDs, Since: timePtr(q.Since), Until: timePtr(q.Until), RowLimit: limit32(q.Limit),
	})
	return entriesOf(rows), err
}

// FollowUpsDue implements memory.Store.
func (s *Store) FollowUpsDue(
	ctx context.Context, channelID uuid.UUID, kind memory.Kind, from, to time.Time, after uuid.UUID, limit int,
) ([]memory.Entry, error) {
	rows, err := s.q(ctx).FollowUpsDue(ctx, gen.FollowUpsDueParams{
		ChannelID: channelID, Kind: string(kind), FromAt: from, ToAt: to, After: after, Lim: limit32(limit),
	})
	return entriesOf(rows), err
}

// ExpiringEntries implements memory.Store.
func (s *Store) ExpiringEntries(ctx context.Context, e memory.Expiry, after uuid.UUID, limit int) ([]memory.Entry, error) {
	rows, err := s.q(ctx).ExpiringEntries(ctx, gen.ExpiringEntriesParams{
		Before: e.Before, After: after, InChannel: idPtr(e.Channel), RowLimit: limit32(limit),
	})
	return entriesOf(rows), err
}

// DeleteEntries implements memory.Store.
func (s *Store) DeleteEntries(ctx context.Context, ids []uuid.UUID) error {
	return s.q(ctx).DeleteEntries(ctx, ids)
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
		By: memory.By{Kind: memory.ByKind(maybe.Value(r.ByKind)), RunID: maybe.Value(r.ByRun)}, Acting: r.Acting, Foreign: foreignOf(r.ForeignInput),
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

// EntriesOfMessage implements memory.Store.
func (s *Store) EntriesOfMessage(ctx context.Context, messageID uuid.UUID) ([]memory.Entry, error) {
	rows, err := s.q(ctx).EntriesOfMessage(ctx, &messageID)
	return entriesOf(rows), err
}

// LockHolds implements memory.Store; in InTx.
func (s *Store) LockHolds(ctx context.Context) error {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return errors.New("memory/postgres: LockHolds outside InTx")
	}
	return s.q(ctx).LockHolds(ctx)
}

// ProposalsIn implements memory.Store.
func (s *Store) ProposalsIn(ctx context.Context, channels []uuid.UUID, afterAt time.Time, afterID uuid.UUID, limit int) ([]memory.Entry, error) {
	if afterAt.IsZero() {
		afterAt = time.Unix(0, 0)
	}
	rows, err := s.q(ctx).ProposalsIn(ctx, gen.ProposalsInParams{
		ChannelIds: channels, AfterAt: afterAt, AfterID: afterID, RowLimit: limit32(limit),
	})
	return entriesOf(rows), err
}
