// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package polls is chat's part for polls (docs/explanation/documents-and-polls.md): a message with a
// form derived from the poll, posted in the message's transaction
// (Prepare, Attach), voted on as the form is answered (chat/forms), and
// closed by its sender, a channel owner (chat/forms) or the api's poll
// round at its time, which also reminds those who have not voted. It
// builds on chat's kernel (chat.Kernel).
package polls

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Closing is what closing a poll needs of a transaction.
type Closing interface {
	// PollForUpdate reads a message's poll and locks it until the end of
	// the transaction; ErrNotFound for a message that is no poll.
	PollForUpdate(ctx context.Context, messageID uuid.UUID) (chat.Poll, error)
	// MarkPollClosed notes that poll.closed was written.
	MarkPollClosed(ctx context.Context, messageID uuid.UUID, at time.Time) error
	// PollAbstainers lists the members of the poll's conversation who have
	// not voted.
	PollAbstainers(ctx context.Context, messageID uuid.UUID) ([]uuid.UUID, error)
	// Notify asks notify in the transaction (chat.Store).
	Notify(ctx context.Context, messages ...notify.Message) error
	// Large reports whether the conversation is large (ADR 0032).
	Large(ctx context.Context, channelID uuid.UUID) (bool, error)
	// An anonymous poll is sealed at closing (Seal), under the holds'
	// lock.
	BallotBox
	chat.HoldStore
}

// Store is what the poll round keeps in chat's database; chat's postgres
// store implements it.
type Store interface {
	chat.Store
	Closing
	BallotBoxSealed
	BlindBox
	InteractionForUpdate(ctx context.Context, messageID uuid.UUID) (chat.Interaction, error)
	UpdateInteraction(ctx context.Context, i chat.Interaction) error
	// MarkPollReminded notes that the reminder went.
	MarkPollReminded(ctx context.Context, messageID uuid.UUID, at time.Time) error
	// DuePolls lists up to limit polls not told closed whose closing or
	// reminder is due at now.
	DuePolls(ctx context.Context, now time.Time, limit int) ([]uuid.UUID, error)
	// PollsClosedAsForms lists up to limit polls not told closed whose
	// form a release that knows no polls closed.
	PollsClosedAsForms(ctx context.Context, limit int) ([]uuid.UUID, error)
	// OpenAnonymousPolls lists up to limit anonymous polls not closed.
	OpenAnonymousPolls(ctx context.Context, limit int) ([]uuid.UUID, error)
}

// Service is the polls' round.
type Service struct {
	k     chat.Kernel
	store Store
	// keys are the slots for making ballot keys (keysAtOnce).
	keys chan struct{}
}

// New builds the polls on chat's core and store.
func New(core *chat.Service, store Store) *Service {
	return &Service{k: core.Kernel(), store: store, keys: make(chan struct{}, keysAtOnce)}
}
