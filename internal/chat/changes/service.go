// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package changes is what changed since a position (ADR 0032): in one
// conversation after its position (Changes), for one person since a
// cursor (Sync), and the prune of both logs. A browser, an API key or an
// agent that holds state asks for the rest instead of loading it again.
// It builds on chat's kernel (chat.Kernel).
package changes

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Kept is how long a change is kept; a cursor or a position older than
// that resets its holder.
const Kept = 30 * 24 * time.Hour

// MaxPersonal is how many personal changes Sync returns; a person with
// more since their cursor is reset, which costs them one reload.
const MaxPersonal = 1000

// Personal is one change chat told a person on their own topic: its kind,
// as the realtime event names it, and what it concerns, zero for none.
type Personal struct {
	Kind         chat.EventType
	ChannelID    uuid.UUID
	MessageID    uuid.UUID
	ThreadRootID uuid.UUID
}

// Point is where a read of changes starts from next time: the database's
// name, which a restore into another cluster changes, and the oldest
// transaction that was still running.
type Point struct {
	Epoch string
	Xmin  uint64
}

// Store is what the changes read and prune of chat's database beyond
// chat's store; chat's postgres store implements it.
type Store interface {
	chat.Store
	// ChangesSince lists what changed in a conversation after a position,
	// oldest first, at most limit, with its position now; Reset when the
	// changes after since are not all kept.
	ChangesSince(ctx context.Context, channelID uuid.UUID, since int64, limit int) (Since, error)
	// SyncPoint is the point for the next read; it is taken before the
	// read, so what commits in between is read now and again next time.
	SyncPoint(ctx context.Context) (Point, error)
	// HeadsSince lists the heads of userID's conversations that a
	// transaction at or after xmin moved, within reach when it is set.
	HeadsSince(ctx context.Context, userID uuid.UUID, xmin uint64, reach []uuid.UUID) ([]chat.Head, error)
	// ThreadsSince lists the positions of the threads userID follows in
	// their conversations that a transaction at or after xmin moved,
	// within reach when it is set.
	ThreadsSince(ctx context.Context, userID uuid.UUID, xmin uint64, reach []uuid.UUID) ([]chat.ThreadHead, error)
	// PersonalSince lists what chat told userID in a transaction at or
	// after xmin, oldest first, at most limit.
	PersonalSince(ctx context.Context, userID uuid.UUID, xmin uint64, limit int) ([]Personal, error)
	// PruneChanges deletes the changes of conversations and people from
	// before a time, a batch at a time and without a conversation's head,
	// and returns how many.
	PruneChanges(ctx context.Context, before time.Time) (int, error)
	// MemberIDsOfChannel lists who is in a conversation, by id alone.
	MemberIDsOfChannel(ctx context.Context, channelID uuid.UUID) ([]uuid.UUID, error)
	// Large reports whether a conversation is large (chat.LargeFrom).
	Large(ctx context.Context, channelID uuid.UUID) (bool, error)
	// HeadTopicsOf lists a person's large conversations, those read most
	// recently first, or with reach the person's conversations among it,
	// most at most.
	HeadTopicsOf(ctx context.Context, userID uuid.UUID, reach []uuid.UUID, most int) ([]uuid.UUID, error)
}

// Service reads and prunes the changes.
type Service struct {
	k     chat.Kernel
	store Store
}

// New builds the changes on chat's core and store.
func New(core *chat.Service, store Store) *Service {
	return &Service{k: core.Kernel(), store: store}
}

// Prune deletes the changes older than Kept and returns how many; the
// retention sweep runs it. It checks no caller.
func (s *Service) Prune(ctx context.Context) (int, error) {
	return s.store.PruneChanges(ctx, s.k.Now().Add(-Kept))
}
