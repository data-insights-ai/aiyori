// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package changes

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Of lists what changed in a conversation after the position since,
// oldest first (ADR 0032): a client that holds the conversation up to a
// position asks for the rest instead of loading it again, and learns
// from Reset when that is no longer possible. Whoever reads the
// conversation reads its changes, which name messages and no text. A
// negative position is the start.
func (s *Service) Of(ctx context.Context, channelID uuid.UUID, since int64, limit int) (chat.Changes, error) {
	if _, err := s.k.AccessTo(ctx, channelID); err != nil {
		return chat.Changes{}, err
	}
	if limit <= 0 || limit > chat.MaxChanges {
		limit = chat.MaxChanges
	}
	return s.store.ChangesSince(ctx, channelID, max(since, 0), limit)
}
