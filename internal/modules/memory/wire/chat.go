// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// chat's core and parts under names of their own, so chats can embed them
// side by side.
type (
	chatCore     = chat.Service
	messagesPart = messages.Service
	pollsPart    = polls.Service
)

// chats is chat's core with the parts of it the module uses: its
// memory.Chat port.
type chats struct {
	*chatCore
	*messagesPart
	*pollsPart
	channels *channels.Service
}

// chatsOf is core's chat with those parts.
func chatsOf(core module.Core) chats {
	return chats{core.Chat, core.ChatParts.Messages, core.ChatParts.Polls, core.ChatParts.Channels}
}

// MyChannels implements memory.Chat.
func (c chats) MyChannels(ctx context.Context, after uuid.UUID, limit int, readableBy *uuid.UUID) (chat.Page[chat.ChannelView], error) {
	return c.channels.MyChannels(ctx, after, limit, readableBy)
}
