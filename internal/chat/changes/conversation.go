// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package changes

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// MaxChanges is how many changes ChangesSince returns at most; a caller
// that gets as many asks again from the last one.
const MaxChanges = 500

// Change is one change of a conversation at its position (ADR 0032): its
// kind, as the realtime event of the same change names it, and the
// message and thread it concerns, zero for none. Identifiers only; what
// changed is read through the API.
type Change struct {
	Seq          int64
	Kind         chat.EventType
	MessageID    uuid.UUID
	ThreadRootID uuid.UUID
}

// Changes is what changed in a conversation after a position.
type Changes struct {
	// Items are the changes, oldest first, at most MaxChanges.
	Items []Change
	// Seq is the conversation's position now; a caller that has read
	// Items to it is up to date.
	Seq int64
	// Reset says the changes after the position asked for are no longer
	// all kept (or it lies past Seq): Items is empty and the caller loads
	// the conversation anew, from Seq.
	Reset bool
}

// After is what a holder of the position since is told of a
// conversation at head, given the kept changes after since, oldest first:
// them, when they are the very next ones without a gap; nothing, at the
// head; and a reset when one of them is no longer kept (it was pruned, or
// was before changes were kept) or since is past the head, a position the
// conversation never had. Every change is checked, not the first alone: a
// prune deletes in batches of no order, so a hole may lie between two
// kept changes.
func After(since, head int64, items []Change) Changes {
	if since == head {
		return Changes{Seq: head}
	}
	if since > head || len(items) == 0 {
		return Changes{Seq: head, Reset: true}
	}
	for i, item := range items {
		if item.Seq != since+1+int64(i) {
			return Changes{Seq: head, Reset: true}
		}
	}
	return Changes{Seq: head, Items: items}
}

// Of lists what changed in a conversation after the position since,
// oldest first (ADR 0032): a client that holds the conversation up to a
// position asks for the rest instead of loading it again, and learns
// from Reset when that is no longer possible. Whoever reads the
// conversation reads its changes, which name messages and no text. A
// negative position is the start.
func (s *Service) Of(ctx context.Context, channelID uuid.UUID, since int64, limit int) (Changes, error) {
	if _, err := s.k.AccessTo(ctx, channelID); err != nil {
		return Changes{}, err
	}
	if limit <= 0 || limit > MaxChanges {
		limit = MaxChanges
	}
	return s.store.ChangesSince(ctx, channelID, max(since, 0), limit)
}
