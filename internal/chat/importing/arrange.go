// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package importing

import (
	"context"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/sidebar"
)

// ImportFavorites adds conversations to a person's favorites, as the
// source had them (sidebar.Favor): one the person placed already stays
// where it is.
func (s *Service) ImportFavorites(ctx context.Context, userID uuid.UUID, channelIDs []uuid.UUID) error {
	if len(channelIDs) == 0 {
		return nil
	}
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		return sidebar.Favor(ctx, tx, events, s.k.Now(), userID, channelIDs)
	})
}

// ImportFollowers makes people follow an imported thread, read up to
// readTo, its newest message: imported history leaves no thread unread.
// Following again changes nothing, and one who unfollowed it here stays
// so, also when an import runs again.
func (s *Service) ImportFollowers(ctx context.Context, rootID uuid.UUID, people []uuid.UUID, readTo uuid.UUID) error {
	if len(people) == 0 {
		return nil
	}
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, _ *chat.Events) error {
		for _, id := range people {
			if err := tx.FollowThread(ctx, rootID, id, readTo, false); err != nil {
				return err
			}
		}
		return nil
	})
}

// Gone are those of ids whose message is no more (retention, erasure) or
// deleted, for the imports module to forget what it recorded of them.
// It checks no caller.
func (s *Service) Gone(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	messages, err := s.store.MessagesByID(ctx, ids)
	if err != nil {
		return nil, err
	}
	there := make(map[uuid.UUID]bool, len(messages))
	for _, m := range messages {
		there[m.ID] = !m.Deleted()
	}
	return slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { return there[id] }), nil
}
