// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat

import (
	"context"
	"uuid"
)

// BroadcastIgnorers is who chose to ignore mentions of a whole channel
// (<@channel>, <@here>, <@all>) in it: notify's ignoreBroadcasts, as in
// Mattermost. Chat tells them of none: <@here> mentions none of them and
// their channel list counts no broadcast there.
type BroadcastIgnorers interface {
	// IgnoringBroadcasts keeps those of userIDs who ignore them in the
	// channel.
	IgnoringBroadcasts(ctx context.Context, channelID uuid.UUID, userIDs []uuid.UUID) ([]uuid.UUID, error)
	// BroadcastsIgnoredBy are the channels in which userID ignores them.
	BroadcastsIgnoredBy(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error)
}

// SetBroadcastIgnorers sets who ignores mentions of a whole channel;
// without it nobody does.
func (s *Service) SetBroadcastIgnorers(b BroadcastIgnorers) { s.presence.ignorers = b }

// BroadcastIgnorers is who ignores mentions of a whole channel, as notify
// tells chat.
func (k Kernel) BroadcastIgnorers() BroadcastIgnorers { return k.s.presence.ignorers }

// noIgnorers knows nobody who ignores broadcasts.
type noIgnorers struct{}

func (noIgnorers) IgnoringBroadcasts(context.Context, uuid.UUID, []uuid.UUID) ([]uuid.UUID, error) {
	return nil, nil
}

func (noIgnorers) BroadcastsIgnoredBy(context.Context, uuid.UUID) ([]uuid.UUID, error) {
	return nil, nil
}
