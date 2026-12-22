// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tasks

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/wake"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Store keeps the tasks. InTx runs fn in one transaction; Emit writes a
// realtime event to the outbox in it.
type Store interface {
	InTx(ctx context.Context, fn func(context.Context, Store) error) error
	Emit(ctx context.Context, e Event) error

	InsertAssistantTask(ctx context.Context, t AssistantTask) error
	AssistantTask(ctx context.Context, id uuid.UUID) (AssistantTask, error)
	AssistantTaskForUpdate(ctx context.Context, id uuid.UUID) (AssistantTask, error)
	UpdateAssistantTask(ctx context.Context, t AssistantTask) error
	SetAssistantTaskStatus(ctx context.Context, id uuid.UUID, status string) error
	DeleteAssistantTask(ctx context.Context, id uuid.UUID) error
	// AssistantTasksOf leaves out a recurring task the upgrade copied: it
	// is listed as its workflow (ADR 0037).
	AssistantTasksOf(ctx context.Context, userID, assistantID, after uuid.UUID, limit int) ([]AssistantTask, error)
	CountAssistantTasksOf(ctx context.Context, userID uuid.UUID) (int, error)
	CountAssistantTasksBy(ctx context.Context, assistantID uuid.UUID) (int, error)
	// ClaimAssistantTask claims the earliest due follow-up or task no
	// instance holds, by the store's clock, for lease, with newID as its
	// attempt unless an earlier attempt gave it one; ErrNotFound when
	// none is due.
	ClaimAssistantTask(ctx context.Context, lease time.Duration, newID uuid.UUID) (AssistantTask, error)
	LongJobsBefore(ctx context.Context, before time.Time, after LongJobCursor, limit int) ([]AssistantTask, error)
	// EraseTasksOf deletes the tasks for a person with their account.
	EraseTasksOf(ctx context.Context, userID uuid.UUID) error
}

// Chat is what the part needs of conversations; *chat.Service is one.
type Chat interface {
	// CanPost checks a post there as the caller.
	CanPost(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) error
	Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error)
	// OpenDirect opens the caller's direct conversation with others: a
	// recurring task answers in its owner's with the assistant.
	OpenDirect(ctx context.Context, others []uuid.UUID) (chat.ChannelView, error)
	// WakeAssistant checks no caller: it opens an assistant's answer
	// that no message asked for, once per reply id.
	WakeAssistant(ctx context.Context, r wake.Request) error
}

// Accounts is what the part needs of identity; *identity.Service is one.
type Accounts interface {
	// PrincipalOf returns the account as it would authenticate now.
	PrincipalOf(ctx context.Context, userID, keyID uuid.UUID) (identity.Principal, error)
	// AssistantAccount is an assistant's account, with its owner;
	// identity.ErrNotFound for any other id.
	AssistantAccount(ctx context.Context, id uuid.UUID) (identity.User, error)
}
