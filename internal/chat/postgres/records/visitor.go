// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
)

// VisitorMessages implements chat.Store: it locks the messages it chose,
// then drops those whose thread a reply committed meanwhile brings under
// a hold; in InTx. When it dropped every one it chooses again, which now
// leaves those out, so an empty answer means none is left.
func (s *Store) VisitorMessages(ctx context.Context, visitorID uuid.UUID, h chat.Held, limit int) ([]records.ExpiredRoot, error) {
	for {
		out, chose, err := s.visitorMessages(ctx, visitorID, h, limit)
		if err != nil || len(out) > 0 || !chose {
			return out, err
		}
	}
}

// visitorMessages chooses once; chose says whether the query found any.
func (s *Store) visitorMessages(ctx context.Context, visitorID uuid.UUID, h chat.Held, limit int) ([]records.ExpiredRoot, bool, error) {
	a := heldArgs(h)
	rows, err := s.q(ctx).VisitorMessages(ctx, gen.VisitorMessagesParams{
		Visitor: visitorID, Kinds: a.kinds, Ids: a.ids, Froms: a.froms, Tos: a.tos,
		RowLimit: safecast.IntToInt32(min(limit, 10000)),
	})
	if err != nil || len(rows) == 0 {
		return nil, false, err
	}
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	held, err := s.q(ctx).HeldThreads(ctx, gen.HeldThreadsParams{Roots: ids, Kinds: a.kinds, Ids: a.ids, Froms: a.froms, Tos: a.tos})
	if err != nil {
		return nil, true, err
	}
	out := make([]records.ExpiredRoot, 0, len(rows))
	for _, r := range rows {
		if !slices.Contains(held, r.ID) {
			out = append(out, records.ExpiredRoot{ID: r.ID, ChannelID: r.ChannelID})
		}
	}
	return out, true, nil
}

// DeleteReactionsBy implements chat.Store; in InTx. Those on held messages
// go to the hold.
func (s *Store) DeleteReactionsBy(ctx context.Context, userID uuid.UUID, h chat.Held) error {
	a := heldArgs(h)
	return s.q(ctx).DeleteReactionsBy(ctx, gen.DeleteReactionsByParams{UserID: userID, Kinds: a.kinds, Ids: a.ids, Froms: a.froms, Tos: a.tos})
}

// DeleteAcknowledgementsBy implements records.VisitorStore; in InTx, as
// DeleteReactionsBy.
func (s *Store) DeleteAcknowledgementsBy(ctx context.Context, userID uuid.UUID, h chat.Held) error {
	a := heldArgs(h)
	return s.q(ctx).DeleteAcknowledgementsBy(ctx, gen.DeleteAcknowledgementsByParams{UserID: userID, Kinds: a.kinds, Ids: a.ids, Froms: a.froms, Tos: a.tos})
}

// ReleaseUploadsBy implements chat.Store.
func (s *Store) ReleaseUploadsBy(ctx context.Context, uploaderID uuid.UUID, at time.Time) error {
	return s.q(ctx).ReleaseUploadsBy(ctx, gen.ReleaseUploadsByParams{At: at, Uploader: uploaderID})
}

// ChannelsCreatedBy implements chat.Store.
func (s *Store) ChannelsCreatedBy(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	return s.q(ctx).ChannelsCreatedBy(ctx, userID)
}

// ForgetMember implements chat.Store; the caller runs it in InTx.
func (s *Store) ForgetMember(ctx context.Context, userID uuid.UUID, h chat.Held) ([]uuid.UUID, error) {
	channels, err := s.q(ctx).DeleteMembershipsOf(ctx, userID)
	if err != nil {
		return nil, err
	}
	// Deleting the memberships noted where an anonymous poll was open
	// (chat.poll_leavers); a forgotten visitor leaves no such note but
	// where a hold covers an open one, whose closing names them, as an
	// erasure (ErasePersonal).
	a := heldArgs(h)
	if err := s.q(ctx).EraseLeaverOf(ctx, gen.EraseLeaverOfParams{UserID: userID, Kinds: a.kinds, Ids: a.ids, Froms: a.froms, Tos: a.tos}); err != nil {
		return nil, err
	}
	return channels, s.q(ctx).DeleteSidebarOf(ctx, userID)
}

// VisitorTrace implements chat.Store.
func (s *Store) VisitorTrace(ctx context.Context, visitorID uuid.UUID, h chat.Held) ([]records.ExpiredRoot, error) {
	a := heldArgs(h)
	rows, err := s.q(ctx).VisitorTrace(ctx, gen.VisitorTraceParams{Visitor: visitorID, Kinds: a.kinds, Ids: a.ids, Froms: a.froms, Tos: a.tos})
	out := make([]records.ExpiredRoot, len(rows))
	for i, r := range rows {
		out[i] = records.ExpiredRoot{ID: r.ID, ChannelID: r.ChannelID}
	}
	return out, err
}
