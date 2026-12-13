// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package drafts

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// Store keeps the drafts. InTx runs fn in one transaction; Emit writes to
// the outbox in it.
type Store interface {
	InTx(ctx context.Context, fn func(context.Context, Store) error) error
	Emit(ctx context.Context, e Event) error

	SaveDraft(ctx context.Context, d Draft) (Draft, error)
	DraftAt(ctx context.Context, userID uuid.UUID, place Place) (Draft, error)
	CountDrafts(ctx context.Context, userID uuid.UUID) (int, error)
	DeleteDraftAt(ctx context.Context, userID uuid.UUID, place Place) error
	DeleteDraft(ctx context.Context, userID, id uuid.UUID) (Draft, error)
	DraftsOf(ctx context.Context, l module.Listing, textLength int) ([]Draft, error)
	// Summary counts a person's drafts and names their channels, within
	// channels when it is not nil (a key limited to them).
	Summary(ctx context.Context, userID uuid.UUID, channels []uuid.UUID) (Summary, error)

	AllOf(ctx context.Context, userID uuid.UUID) ([]Draft, error)
	ErasePerson(ctx context.Context, userID uuid.UUID) error
	// DeleteDraftsBefore deletes up to limit drafts last saved before
	// before and returns the change each of them is for its person.
	DeleteDraftsBefore(ctx context.Context, before time.Time, limit int) ([]Event, error)
}

// Chat is what the module needs of the chat service: whether the caller
// may post to a place now, and the check of a post's text.
type Chat interface {
	CanPost(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) error
}
