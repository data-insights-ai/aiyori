// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chattest

import (
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/answers"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/chat/forms"
	"github.com/data-insights-ai/aiyori/internal/chat/history"
	"github.com/data-insights-ai/aiyori/internal/chat/importing"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/chat/observing"
	"github.com/data-insights-ai/aiyori/internal/chat/organizing"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
	"github.com/data-insights-ai/aiyori/internal/chat/reactions"
	"github.com/data-insights-ai/aiyori/internal/chat/reading"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/chat/relayed"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/chat/sidebar"
	"github.com/data-insights-ai/aiyori/internal/chat/statistics"
)

var (
	_ chat.Store       = (*Store)(nil)
	_ presence.Store   = (*Store)(nil)
	_ search.Store     = (*Store)(nil)
	_ reactions.Store  = (*Store)(nil)
	_ importing.Store  = (*Store)(nil)
	_ files.Store      = (*Store)(nil)
	_ records.Store    = (*Store)(nil)
	_ statistics.Store = (*Store)(nil)
	_ organizing.Store = (*Store)(nil)
	_ sidebar.Store    = (*Store)(nil)
	_ reading.Store    = (*Store)(nil)
	_ relayed.Store    = (*Store)(nil)
	_ answers.Store    = (*Store)(nil)
	_ observing.Store  = (*Store)(nil)
	_ forms.Store      = (*Store)(nil)
	_ channels.Store   = (*Store)(nil)
	_ history.Store    = (*Store)(nil)
	_ messages.Store   = (*Store)(nil)
	_ chat.Accounts    = Accounts(nil)
	_ search.Names     = Names(nil)
)
