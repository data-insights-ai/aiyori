// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package history is how a conversation is read back: a channel's and a
// thread's messages, newest first, around a message or after a cursor,
// and the versions of a message. Reading one message stays in the root
// (Message), which every operation passes. It builds on chat's kernel
// (chat.Kernel).
package history

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Store is what the history reads of chat's database beyond chat's
// store: the lists newer than a cursor; chat's postgres store implements
// it.
type Store interface {
	chat.Store
	// MessagesOfChannelAfter lists the same messages newer than the cursor
	// id, oldest first; within as there.
	MessagesOfChannelAfter(ctx context.Context, channelID, after uuid.UUID, limit int, within *chat.ReadBounds) ([]chat.Message, error)
	// RepliesOfAfter lists a thread's replies newer than the cursor id,
	// oldest first.
	RepliesOfAfter(ctx context.Context, rootID, after uuid.UUID, limit int, within *chat.ReadBounds) ([]chat.Message, error)
}

// Service is a conversation's history: its channel's and threads' lists
// and a message's versions.
type Service struct {
	k     chat.Kernel
	store Store
}

// New builds the history on chat's core and store.
func New(core *chat.Service, store Store) *Service {
	return &Service{k: core.Kernel(), store: store}
}
