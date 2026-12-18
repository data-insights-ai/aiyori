// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/answers"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/chat/forms"
	"github.com/data-insights-ai/aiyori/internal/chat/history"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/chat/observing"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
	"github.com/data-insights-ai/aiyori/internal/chat/reactions"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// chat's core and parts under names of their own, so chatParts can embed
// them side by side.
type (
	chatCore      = chat.Service
	searchPart    = search.Service
	reactionsPart = reactions.Service
	filesPart     = files.Service
	answersPart   = answers.Service
	observingPart = observing.Service
	formsPart     = forms.Service
	pollsPart     = polls.Service
	wakePart      = wake.Service
	historyPart   = history.Service
	channelsPart  = channels.Service
	messagesPart  = messages.Service
)

// chatParts is chat's core with the parts of it the assistant uses.
type chatParts struct {
	*chatCore
	*searchPart
	*reactionsPart
	*filesPart
	*answersPart
	*observingPart
	*formsPart
	*pollsPart
	*wakePart
	*historyPart
	*channelsPart
	*messagesPart
}

// chatsOf is core's chat with its parts.
func chatsOf(core module.Core) chatParts { return chatsWith(core.Chat, core.ChatParts) }

// chatsWith is chat's core c with its parts p.
func chatsWith(c *chat.Service, p module.ChatParts) chatParts {
	return chatParts{c, p.Search, p.Reactions, p.Files, p.Answers, p.Observing, p.Forms, p.Polls, p.Wake, p.History, p.Channels, p.Messages}
}
