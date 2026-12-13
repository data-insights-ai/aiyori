// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts/internal/postgres/gen"
)

// SaveDraft implements drafts.Store.
func (s *Store) SaveDraft(ctx context.Context, d drafts.Draft) (drafts.Draft, error) {
	row, err := s.q(ctx).SaveDraft(ctx, gen.SaveDraftParams{
		ID: d.ID, UserID: d.UserID, ChannelID: d.ChannelID, ThreadRootID: idPtr(d.ThreadRootID),
		Markdown: d.Markdown, UpdatedAt: d.UpdatedAt,
	})
	return toDraft(row), err
}

// DraftAt implements drafts.Store.
func (s *Store) DraftAt(ctx context.Context, userID uuid.UUID, place drafts.Place) (drafts.Draft, error) {
	row, err := s.q(ctx).DraftAt(ctx, gen.DraftAtParams{UserID: userID, ChannelID: place.ChannelID, ThreadRootID: idPtr(place.ThreadRootID)})
	return toDraft(row), mapErr(err)
}

// CountDrafts implements drafts.Store.
func (s *Store) CountDrafts(ctx context.Context, userID uuid.UUID) (int, error) {
	n, err := s.q(ctx).CountDrafts(ctx, userID)
	return int(n), err
}

// DeleteDraftAt implements drafts.Store.
func (s *Store) DeleteDraftAt(ctx context.Context, userID uuid.UUID, place drafts.Place) error {
	return s.q(ctx).DeleteDraftAt(ctx, gen.DeleteDraftAtParams{UserID: userID, ChannelID: place.ChannelID, ThreadRootID: idPtr(place.ThreadRootID)})
}

// DeleteDraft implements drafts.Store.
func (s *Store) DeleteDraft(ctx context.Context, userID, id uuid.UUID) (drafts.Draft, error) {
	row, err := s.q(ctx).DeleteDraft(ctx, gen.DeleteDraftParams{UserID: userID, ID: id})
	return toDraft(row), mapErr(err)
}

// DraftsOf implements drafts.Store.
func (s *Store) DraftsOf(ctx context.Context, l module.Listing, textLength int) ([]drafts.Draft, error) {
	k := keyOf(l)
	rows, err := s.q(ctx).DraftsOf(ctx, gen.DraftsOfParams{UserID: l.UserID, Channels: l.Channels, Continues: k.continues, AfterAt: k.at, AfterID: k.id,
		RowLimit: limit32(l.Limit), TextLength: limit32(textLength)})
	if err != nil {
		return nil, err
	}
	out := make([]drafts.Draft, len(rows))
	for i, r := range rows {
		out[i] = toDraft(gen.DraftsDraft(r))
	}
	return out, nil
}

func toDraft(r gen.DraftsDraft) drafts.Draft {
	return drafts.Draft{
		ID: r.ID, UserID: r.UserID, ChannelID: r.ChannelID, ThreadRootID: maybe.Value(r.ThreadRootID),
		Markdown: r.Markdown, UpdatedAt: r.UpdatedAt,
	}
}

// Summary implements drafts.Store.
func (s *Store) Summary(ctx context.Context, userID uuid.UUID, channels []uuid.UUID) (drafts.Summary, error) {
	row, err := s.q(ctx).DraftSummary(ctx, gen.DraftSummaryParams{UserID: userID, Channels: channels})
	return drafts.Summary{Drafts: int(row.Drafts), Channels: row.Channels}, err
}

// AllOf implements drafts.Store.
func (s *Store) AllOf(ctx context.Context, userID uuid.UUID) ([]drafts.Draft, error) {
	rows, err := s.q(ctx).AllDraftsOf(ctx, userID)
	out := make([]drafts.Draft, len(rows))
	for i, r := range rows {
		out[i] = toDraft(r)
	}
	return out, err
}

// ErasePerson implements drafts.Store.
func (s *Store) ErasePerson(ctx context.Context, userID uuid.UUID) error {
	return s.q(ctx).DeleteDraftsOf(ctx, userID)
}

// DeleteDraftsBefore implements drafts.Store.
func (s *Store) DeleteDraftsBefore(ctx context.Context, before time.Time, limit int) ([]drafts.Event, error) {
	rows, err := s.q(ctx).DeleteDraftsBefore(ctx, gen.DeleteDraftsBeforeParams{Before: before, RowLimit: safecast.IntToInt32(limit)})
	out := make([]drafts.Event, len(rows))
	for i, r := range rows {
		out[i] = drafts.Event{Type: drafts.DraftsChanged, UserID: r.UserID, ChannelID: r.ChannelID}
	}
	return out, err
}
