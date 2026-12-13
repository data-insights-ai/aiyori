// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notify

import (
	"context"
	"uuid"
)

// IgnoringBroadcasts keeps those of ids who ignore mentions of the whole
// channel in it (ChannelSettings.IgnoreBroadcasts); chat leaves them out of
// <@here> (chat.BroadcastIgnorers). It checks no caller.
func (s *Service) IgnoringBroadcasts(ctx context.Context, channelID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	overrides, err := s.store.ChannelSettingsOf(ctx, channelID, ids)
	if err != nil {
		return nil, err
	}
	var out []uuid.UUID
	for id, c := range overrides {
		if c.IgnoreBroadcasts {
			out = append(out, id)
		}
	}
	return out, nil
}

// BroadcastsIgnoredBy are the channels in which userID ignores mentions
// of the whole channel; chat counts none there. It checks no caller.
func (s *Service) BroadcastsIgnoredBy(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	overrides, err := s.store.ChannelSettingsOfUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	var out []uuid.UUID
	for _, c := range overrides {
		if c.IgnoreBroadcasts {
			out = append(out, c.ChannelID)
		}
	}
	return out, nil
}
