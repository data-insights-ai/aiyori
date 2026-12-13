// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package reading is how far each person read: their read position in a
// channel, forward and back (marking unread), and in each thread they
// follow, with the list of those threads. Following a thread starts in
// the root, inside the transaction that posts the reply or the mention,
// or by choice (SetFollowing), which also unfollows.
// It builds on chat's kernel (chat.Kernel).
package reading

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Store is what reading keeps in chat's database: chat's store with the
// read positions; chat's postgres store implements it.
type Store interface {
	chat.Store
	// MarkRead moves a member's read position forward to messageID, and
	// records when they marked it (at); it never moves it back.
	MarkRead(ctx context.Context, channelID, userID, messageID uuid.UUID, at time.Time) error
	// SetReadPosition sets a member's read position as given, back too
	// (marking unread); zero when they have read nothing.
	SetReadPosition(ctx context.Context, channelID, userID, messageID uuid.UUID) error
	// MarkThreadRead moves a person's read position forward to readID,
	// and records when they marked it (at), also in a thread they do not
	// follow, without making them follow it; false when they had read
	// further.
	MarkThreadRead(ctx context.Context, rootID, userID, readID uuid.UUID, at time.Time) (bool, error)
	// SetThreadRead makes userID follow the thread with the read position
	// as given, back too (marking unread); zero when none of it is read.
	SetThreadRead(ctx context.Context, rootID, userID, readID uuid.UUID) error
	// SetThreadFollowing makes userID follow or unfollow the thread by
	// choice, keeping their read position; a new row starts at the newest
	// reply. False when it was so already.
	SetThreadFollowing(ctx context.Context, rootID, userID uuid.UUID, following bool) (bool, error)
	// ThreadsOfUser lists the followed threads with replies older than
	// before, in conversations the person may read (public ones only with
	// publicReads: no guest), newest reply first; a non-nil reach keeps only
	// those channels, unreadOnly only threads with unread replies.
	ThreadsOfUser(ctx context.Context, q ThreadsQuery) ([]FollowedThread, error)
}

// Service is the read positions.
type Service struct {
	k     chat.Kernel
	store Store
}

// New builds the read positions on chat's core and store.
func New(core *chat.Service, store Store) *Service {
	return &Service{k: core.Kernel(), store: store}
}

// ThreadsQuery is which of a person's followed threads ThreadsOfUser
// lists.
type ThreadsQuery struct {
	UserID uuid.UUID
	// Reach, when not nil, keeps only threads in these channels (a key
	// limited to channels).
	Reach []uuid.UUID
	// Roots, when not nil, keeps only the threads of these first messages.
	Roots []uuid.UUID
	// PublicReads lets the person read public channels they are not in
	// (no guest).
	PublicReads bool
	// UnreadOnly keeps only threads with replies from others they have
	// not read.
	UnreadOnly bool
	// Before is the cursor: threads whose newest reply is older.
	Before uuid.UUID
	Limit  int
}
