// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chattest

import (
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/answers"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/chat/forms"
	"github.com/data-insights-ai/aiyori/internal/chat/history"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
)

// The core's and parts' services under names of their own, so Chats can
// embed them side by side.
type (
	core         = chat.Service
	filesPart    = files.Service
	answersPart  = answers.Service
	formsPart    = forms.Service
	wakePart     = wake.Service
	channelsPart = channels.Service
	historyPart  = history.Service
	messagesPart = messages.Service
)

// Chats is chat's core with the parts a module's port spans, on one
// store, as the modules' wiring hands them; for the modules' tests.
type Chats struct {
	*core
	*filesPart
	*answersPart
	*formsPart
	*wakePart
	*channelsPart
	*historyPart
	*messagesPart
}

// PartsStore is a store the parts of Chats run on: this package's or
// chat's postgres store.
type PartsStore interface {
	files.Store
	answers.Store
	forms.Store
	channels.Store
	history.Store
}

// WithParts is core with its parts on store.
func WithParts(c *chat.Service, store PartsStore) Chats {
	uploads := files.New(c, store)
	return Chats{
		c, uploads, answers.New(c, store, uploads), forms.New(c, store), wake.New(c, store),
		channels.New(c, store), history.New(c, store), messages.New(c, store),
	}
}

// Core is the core the parts are on.
func (c Chats) Core() *chat.Service { return c.core }
