// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package parts names the services of chat's parts (internal/chat/<part>)
// once, for the modules (module.ChatParts) and internal/app. The public
// HTTP adapter gets a narrower struct of only the parts it serves.
package parts

import (
	"github.com/data-insights-ai/aiyori/internal/chat/acknowledging"
	"github.com/data-insights-ai/aiyori/internal/chat/answers"
	"github.com/data-insights-ai/aiyori/internal/chat/changes"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/chat/forms"
	"github.com/data-insights-ai/aiyori/internal/chat/grouplinks"
	"github.com/data-insights-ai/aiyori/internal/chat/history"
	"github.com/data-insights-ai/aiyori/internal/chat/importing"
	"github.com/data-insights-ai/aiyori/internal/chat/labels"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/chat/observing"
	"github.com/data-insights-ai/aiyori/internal/chat/organizing"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
	"github.com/data-insights-ai/aiyori/internal/chat/reactions"
	"github.com/data-insights-ai/aiyori/internal/chat/reading"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/chat/relayed"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/chat/sidebar"
	"github.com/data-insights-ai/aiyori/internal/chat/statistics"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
)

// Parts are the services of chat's parts.
type Parts struct {
	Presence   *presence.Service
	Search     *search.Service
	Reactions  *reactions.Service
	Acks       *acknowledging.Service
	Importing  *importing.Service
	Files      *files.Service
	Records    *records.Service
	Statistics *statistics.Service
	Organizing *organizing.Service
	Sidebar    *sidebar.Service
	Reading    *reading.Service
	Relayed    *relayed.Service
	Answers    *answers.Service
	Observing  *observing.Service
	Forms      *forms.Service
	Polls      *polls.Service
	Wake       *wake.Service
	Channels   *channels.Service
	GroupLinks *grouplinks.Service
	Labels     *labels.Service
	History    *history.Service
	Changes    *changes.Service
	Messages   *messages.Service
}
