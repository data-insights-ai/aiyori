// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// chat's core and parts under names of their own, so chats can embed
// them side by side.
type (
	chatCore     = chat.Service
	filesPart    = files.Service
	wakePart     = wake.Service
	channelsPart = channels.Service
	messagesPart = messages.Service
)

// chats is chat's core with the parts of it the module uses: its
// meetings.Chat port.
type chats struct {
	*chatCore
	*filesPart
	*wakePart
	*channelsPart
	*messagesPart
}

// chatsOf is core's chat with those parts.
func chatsOf(core module.Core) chats {
	return chats{core.Chat, core.ChatParts.Files, core.ChatParts.Wake, core.ChatParts.Channels, core.ChatParts.Messages}
}
