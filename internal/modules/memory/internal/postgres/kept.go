// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/internal/postgres/gen"
)

// InsertKept implements memory.Store.
func (s *Store) InsertKept(ctx context.Context, k memory.KeptEntry) error {
	e := k.Entry
	foreign, err := foreignJSON(e.Foreign)
	if err != nil {
		return err
	}
	return s.q(ctx).InsertKept(ctx, gen.InsertKeptParams{
		ID: k.ID, EntryID: e.ID, ChannelID: e.ChannelID, Kind: string(e.Kind), State: string(e.State), Text: e.Text,
		MessageID: idPtr(e.MessageID), MessageAt: e.MessageAt, OwnerID: idPtr(e.OwnerID), DueAt: timePtr(e.DueAt),
		ProposedBy: idPtr(e.ProposedBy), RequestedBy: idPtr(e.RequestedBy), ConfirmedBy: idPtr(e.ConfirmedBy),
		ConfirmedAt: timePtr(e.ConfirmedAt), ClosedAt: timePtr(e.ClosedAt), CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt,
		ByKind: maybe.Of(string(e.By.Kind)), ByRun: idPtr(e.By.RunID), Acting: e.Acting, ForeignInput: foreign,
		ReplacedAt: k.At, ReplacedBy: idPtr(k.By), Removed: k.Removed,
	})
}

// KeptEntries implements memory.Store.
func (s *Store) KeptEntries(ctx context.Context, f memory.KeptFilter, after uuid.UUID, limit int) ([]memory.KeptEntry, error) {
	rows, err := s.q(ctx).KeptEntries(ctx, gen.KeptEntriesParams{
		After: after, InChannel: idPtr(f.Channel), Naming: idPtr(f.Person), RowLimit: limit32(limit),
	})
	out := make([]memory.KeptEntry, len(rows))
	for i, r := range rows {
		out[i] = memory.KeptEntry{ID: r.ID, At: r.ReplacedAt, By: maybe.Value(r.ReplacedBy), Removed: r.Removed, Entry: entryOf(gen.MemoryEntry{
			ID: r.EntryID, ChannelID: r.ChannelID, Kind: r.Kind, State: r.State, Text: r.Text, MessageID: r.MessageID, MessageAt: r.MessageAt,
			OwnerID: r.OwnerID, DueAt: r.DueAt, ProposedBy: r.ProposedBy, RequestedBy: r.RequestedBy, ConfirmedBy: r.ConfirmedBy,
			ConfirmedAt: r.ConfirmedAt, ClosedAt: r.ClosedAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
			ByKind: r.ByKind, ByRun: r.ByRun, Acting: r.Acting, ForeignInput: r.ForeignInput,
		})}
	}
	return out, err
}

// DeleteKept implements memory.Store.
func (s *Store) DeleteKept(ctx context.Context, ids []uuid.UUID) error {
	return s.q(ctx).DeleteKept(ctx, ids)
}

// HeldChannels implements memory.Store.
func (s *Store) HeldChannels(ctx context.Context, channels, people []uuid.UUID, from, to time.Time) ([]uuid.UUID, error) {
	return s.q(ctx).HeldChannels(ctx, gen.HeldChannelsParams{
		FromAt: timePtr(from), ToAt: timePtr(to), Channels: append([]uuid.UUID{}, channels...), People: append([]uuid.UUID{}, people...),
	})
}
