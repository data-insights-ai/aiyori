// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reminders

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Store keeps the reminders. InTx runs fn in one transaction; Emit and
// Notify write to the outbox in it.
type Store interface {
	InTx(ctx context.Context, fn func(context.Context, Store) error) error
	Emit(ctx context.Context, e Event) error
	Notify(ctx context.Context, m notify.Message) error

	InsertReminder(ctx context.Context, r Reminder) error
	Reminder(ctx context.Context, userID, id uuid.UUID) (Reminder, error)
	ReminderForUpdate(ctx context.Context, userID, id uuid.UUID) (Reminder, error)
	UpdateReminder(ctx context.Context, r Reminder) error
	DeleteReminder(ctx context.Context, id uuid.UUID) error
	RemindersOf(ctx context.Context, l module.Listing, due *bool) ([]Reminder, error)
	CountReminders(ctx context.Context, userID uuid.UUID) (int, error)
	CountItemReminders(ctx context.Context, userID uuid.UUID) (int, error)
	// CountRemindersSetBy counts the pending reminders an account set for
	// others: one that fell due waits for its person, not for the setter.
	CountRemindersSetBy(ctx context.Context, assistantID uuid.UUID) (int, error)
	// CountDue counts a person's due reminders, within channels when it
	// is not nil (a key limited to them; a text reminder is in none).
	CountDue(ctx context.Context, userID uuid.UUID, channels []uuid.UUID) (int, error)
	// MarkRemindersDue marks up to limit reminders whose time came as due,
	// locked so that one instance marks each.
	MarkRemindersDue(ctx context.Context, limit int) ([]Reminder, error)

	AllOf(ctx context.Context, userID uuid.UUID) ([]Reminder, error)
	ErasePerson(ctx context.Context, userID uuid.UUID) error
}

// Chat is what the module needs of the chat service: the message a
// reminder is about, checked as the caller may read it.
type Chat interface {
	Message(ctx context.Context, id uuid.UUID) (chat.MessageView, error)
}

// Accounts is what the module needs of identity: a person as they would
// authenticate now, and whether a caller is an assistant.
type Accounts interface {
	PrincipalOf(ctx context.Context, userID, keyID uuid.UUID) (identity.Principal, error)
	AssistantAccount(ctx context.Context, id uuid.UUID) (identity.User, error)
}
