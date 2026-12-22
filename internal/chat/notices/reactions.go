// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notices

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Notifier writes into the outbox of the transaction it is part of.
type Notifier interface {
	Notify(ctx context.Context, messages ...notify.Message) error
}

// ReactionsChanged asks notify, in the transaction that adds or takes back
// a reaction, to bring the author's entry about the message in line with
// its reactions (notify.SourceReaction). It says who reacted, not how:
// notify reads the reactions as they are when it delivers, so requests of
// one message all have its author's one id. A reaction to one's own
// message tells nothing.
func ReactionsChanged(ctx context.Context, tx Notifier, m chat.Message, reactorID uuid.UUID) error {
	if m.AuthorID == (uuid.UUID{}) || m.AuthorID == reactorID {
		return nil
	}
	return tx.Notify(ctx, notify.Request{
		ID: notify.ReactionRequestID(m.ID, m.AuthorID), ChannelID: m.ChannelID, MessageID: m.ID, ThreadRootID: m.ThreadRootID,
		ActorID: reactorID, Recipients: []notify.Recipient{{UserID: m.AuthorID, Source: notify.SourceReaction}},
	})
}
