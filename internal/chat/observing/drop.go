// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package observing

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// DropObserver puts a channel whose observer leaves it, or is disabled,
// back to answering mentions, in the transaction of the removal, so the
// channel never shows an assistant reading that cannot.
func DropObserver(ctx context.Context, tx chat.Store, events *chat.Events, c chat.Channel, userID uuid.UUID) error {
	if c.AssistantMode != chat.AssistantObserve || c.ObserverID != userID {
		return nil
	}
	c.AssistantMode, c.ObserverID, c.ObservePause = chat.AssistantMention, uuid.UUID{}, chat.ObservePause{}
	events.Add(chat.ChannelEvent(chat.ChannelUpdated, c.ID))
	return tx.UpdateChannel(ctx, c)
}
