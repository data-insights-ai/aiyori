// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package forms is what happens to a message's buttons and forms once
// posted: people answering them, their author changing or closing them,
// the list of answers, and an assistant showing one on its open answer.
// Posting a message with its form stays in the root, inside the post's
// transaction. It builds on chat's kernel (chat.Kernel).
package forms

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
)

// Store is what forms keep in chat's database: chat's store with the
// interactions and their answers; chat's postgres store implements it.
type Store interface {
	chat.Store
	// InteractionForUpdate reads a message's interaction and locks it
	// until the end of the transaction; ErrNotFound without one.
	InteractionForUpdate(ctx context.Context, messageID uuid.UUID) (chat.Interaction, error)
	// UpdateInteraction stores the UI, the closing and the time of change.
	UpdateInteraction(ctx context.Context, i chat.Interaction) error
	// InsertInteractionAnswer stores a; false when that person answered.
	InsertInteractionAnswer(ctx context.Context, a chat.InteractionAnswer) (bool, error)
	// ReplaceInteractionAnswer stores a in place of that person's answer,
	// if any; with keep, the replaced one leaves the chat for the legal
	// holds, replaced at a.AnsweredAt.
	ReplaceInteractionAnswer(ctx context.Context, a chat.InteractionAnswer, keep bool) error
	// A poll's closing is told with its form's (polls.Closed).
	polls.Closing
	// InteractionAnswerOf is one person's answer; ErrNotFound without one.
	InteractionAnswerOf(ctx context.Context, messageID, userID uuid.UUID) (chat.InteractionAnswer, error)
	// InteractionAnswers lists a message's answers after the cursor
	// account id, by account id.
	InteractionAnswers(ctx context.Context, messageID, after uuid.UUID, limit int) ([]chat.InteractionAnswer, error)
}

// Service is the forms.
type Service struct {
	k     chat.Kernel
	store Store
}

// New builds the forms on chat's core and store.
func New(core *chat.Service, store Store) *Service {
	return &Service{k: core.Kernel(), store: store}
}
