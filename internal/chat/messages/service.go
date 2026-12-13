// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package messages is posting, editing and deleting a message, and
// quoting one: it composes each operation's one transaction from the
// steps of the parts whose domain they are (mentions, notices, reading's
// follows, files, forms, answers' asking and observing). It builds on
// chat's kernel (chat.Kernel).
package messages

import (
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/answers"
	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
)

// Store is what posting keeps in chat's database: chat's store; chat's
// postgres store implements it.
type Store interface {
	chat.Store
}

// Service is posting, editing and deleting messages.
type Service struct {
	k        chat.Kernel
	store    Store
	mentions *mentions.Service
	asker    answers.Asker
}

// New builds posting on chat's core and store.
func New(core *chat.Service, store Store) *Service {
	return &Service{k: core.Kernel(), store: store, mentions: mentions.New(core, store), asker: answers.NewAsker(core, store)}
}
