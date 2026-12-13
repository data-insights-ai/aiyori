// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/chat/relayed"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// chat's core and parts under names of their own, so chats can embed
// them side by side.
type (
	chatCore     = chat.Service
	relayedPart  = relayed.Service
	channelsPart = channels.Service
	messagesPart = messages.Service
)

// chats is chat's core with the parts of it the module uses: its
// shares.Chat port.
type chats struct {
	*chatCore
	*relayedPart
	*channelsPart
	*messagesPart
}

// chatsOf is core's chat with those parts.
func chatsOf(core module.Core) chats {
	return chats{core.Chat, core.ChatParts.Relayed, core.ChatParts.Channels, core.ChatParts.Messages}
}
