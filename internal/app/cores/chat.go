// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package cores builds the chat and identity cores with their parts
// (internal/chat/<part>, internal/identity/<part>) and the structs that
// fill the ports spanning parts, for every role (serve, work, the demo
// reset and the invitation of the first admin).
package cores

import (
	"context"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/acknowledging"
	"github.com/data-insights-ai/aiyori/internal/chat/answers"
	"github.com/data-insights-ai/aiyori/internal/chat/changes"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/chat/forms"
	"github.com/data-insights-ai/aiyori/internal/chat/grouplinks"
	"github.com/data-insights-ai/aiyori/internal/chat/history"
	chathttp "github.com/data-insights-ai/aiyori/internal/chat/httpapi"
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
	"github.com/data-insights-ai/aiyori/internal/module"
)

// ChatStore is chat's store with the ports of its parts: chat's postgres
// store, or chattest's in tests.
type ChatStore interface {
	chat.Store
	presence.Store
	search.Store
	reactions.Store
	acknowledging.Store
	importing.Store
	files.Store
	records.Store
	statistics.Store
	organizing.Store
	sidebar.Store
	reading.Store
	relayed.Store
	answers.Store
	observing.Store
	forms.Store
	polls.Store
	grouplinks.Store
	labels.Store
	history.Store
	changes.Store
}

// ChatAccounts is identity as chat's core and its statistics ask it.
type ChatAccounts interface {
	chat.Accounts
	statistics.Members
}

// ChatOptions are the options of chat's core and of its parts.
type ChatOptions struct {
	Core     []chat.Option
	Presence []presence.Option
	Search   []search.Option
	Files    []files.Option
}

// Chat builds the chat core on store, which implements its parts' ports
// too, with identity as accounts and blobs for the files, and its parts.
func Chat(store ChatStore, accounts ChatAccounts, blobs chat.BlobStore, opts ChatOptions) (*chat.Service, module.ChatParts) {
	core := chat.NewService(store, accounts, blobs, opts.Core...)
	parts := module.ChatParts{
		Presence:   presence.New(core, store, opts.Presence...),
		Search:     search.New(core, store, opts.Search...),
		Reactions:  reactions.New(core, store),
		Acks:       acknowledging.New(core, store),
		Importing:  importing.New(core, store),
		Files:      files.New(core, store, opts.Files...),
		Records:    records.New(core, store),
		Statistics: statistics.New(core, store, accounts),
		Organizing: organizing.New(core, store),
		Sidebar:    sidebar.New(core, store),
		Reading:    reading.New(core, store),
		Relayed:    relayed.New(core, store),
		Observing:  observing.New(core, store),
		Forms:      forms.New(core, store),
		Polls:      polls.New(core, store),
		Wake:       wake.New(core, store),
		Channels:   channels.New(core, store),
		GroupLinks: grouplinks.New(core, store),
		Labels:     labels.New(core, store),
		History:    history.New(core, store),
		Changes:    changes.New(core, store),
		Messages:   messages.New(core, store),
	}
	parts.Answers = answers.New(core, store, parts.Files)
	core.SetPresence(parts.Presence)
	return core, parts
}

// ChatHandlers is chat's HTTP adapter on its core and parts.
func ChatHandlers(core *chat.Service, parts module.ChatParts) *chathttp.Handlers {
	return chathttp.NewHandlers(core, chatServed(parts))
}

// chatServed are the parts chat's public HTTP adapter serves, named one by
// one: least privilege at the public boundary. The parts that check no
// caller by design (Importing, Records, Relayed, Observing, Wake) stay out,
// so no handler can reach them.
func chatServed(p module.ChatParts) chathttp.Parts {
	return chathttp.Parts{
		Presence: p.Presence, Search: p.Search, Reactions: p.Reactions, Acks: p.Acks, Files: p.Files,
		Statistics: p.Statistics, Organizing: p.Organizing, Sidebar: p.Sidebar, Reading: p.Reading,
		Forms: p.Forms, Channels: p.Channels, GroupLinks: p.GroupLinks, Labels: p.Labels, History: p.History,
		Changes: p.Changes, Messages: p.Messages, Answers: p.Answers, Polls: p.Polls,
	}
}

// chatCore is chat's core under a name of its own, so the structs below
// can embed it beside a part's service.
type chatCore = chat.Service

// RecordChats is chat's core with its records: compliance's Chats.
type RecordChats struct {
	*chatCore
	*records.Service
	changes *changes.Service
}

// PruneChanges implements compliance.Chats.
func (c RecordChats) PruneChanges(ctx context.Context) (int, error) { return c.changes.Prune(ctx) }

// ChatRecords is chat's core with its records.
func ChatRecords(core *chat.Service, parts module.ChatParts) RecordChats {
	return RecordChats{core, parts.Records, parts.Changes}
}
