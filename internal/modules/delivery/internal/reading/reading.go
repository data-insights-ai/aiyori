// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package reading answers the delivery module's questions about messages
// and who read them (delivery.Messages) with chat's parts.
package reading

import (
	"context"
	"errors"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/history"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
)

// page is how many messages one look at a conversation reads.
const page = 20

// Messages implements delivery.Messages.
type Messages struct {
	*messages.Service
	History *history.Service
}

// UnreadIn implements delivery.Messages: it looks for the newest message
// of anyone else in the window, as whoever read that one read the ones
// before it.
func (m Messages) UnreadIn(ctx context.Context, userID, channelID uuid.UUID, since, until time.Time) (bool, error) {
	for before := chat.IDAfter(until); ; {
		p, err := m.History.Messages(ctx, channelID, before, page)
		if errors.Is(err, chat.ErrNotFound) {
			return false, nil // they left it meanwhile
		}
		if err != nil {
			return false, err
		}
		// The page is newest first: the first match decides, or the window's
		// start.
		i := slices.IndexFunc(p.Items, func(msg chat.MessageView) bool {
			return !msg.CreatedAt.After(since) || fromOthers(msg.Message, userID) && !msg.CreatedAt.After(until)
		})
		if i >= 0 && p.Items[i].CreatedAt.After(since) {
			return m.Unread(ctx, userID, channelID, uuid.UUID{}, p.Items[i].ID)
		}
		if i >= 0 || p.Next == (uuid.UUID{}) {
			return false, nil
		}
		before = p.Next
	}
}

// fromOthers reports whether msg is a message of someone other than
// userID that is still there.
func fromOthers(msg chat.Message, userID uuid.UUID) bool {
	return msg.AuthorID != userID && msg.System == nil && !msg.Deleted()
}
