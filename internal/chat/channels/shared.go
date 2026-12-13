// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package channels

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// SharedChannels lists the channels the caller and another account are
// both members of, for that account's profile. Direct conversations are
// left out, as a profile has its own "Message", and archived channels, which
// are over.
func (s *Service) SharedChannels(ctx context.Context, userID, after uuid.UUID, limit int) (chat.Page[chat.Channel], error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return chat.Page[chat.Channel]{}, err
	}
	limit = paging.Limit(limit)
	channels, err := s.store.SharedChannels(ctx, p.UserID, userID, p.Channels, after, limit+1)
	if err != nil {
		return chat.Page[chat.Channel]{}, err
	}
	return chat.PageOf(channels, limit, func(c chat.Channel) uuid.UUID { return c.ID }), nil
}
