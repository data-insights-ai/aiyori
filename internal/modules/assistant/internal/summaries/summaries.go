// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package summaries keeps the summaries of conversations an answer sends
// in place of their older messages, and lets people read and reset those
// of their direct conversations.
package summaries

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
)

// Summary is the stored summary of a conversation's older part, which an
// answer sends instead of those messages once the conversation is over
// its budget. It is data like the messages it covers: it follows their
// retention and deletion and is extended, never written anew, as the
// conversation grows.
type Summary struct {
	SummaryKey
	// PersonID is the person of a direct conversation, who sees, resets
	// and exports it; zero in a channel.
	PersonID uuid.UUID
	Text     string
	// Through is the newest message it covers, Messages all of them, and
	// OldestAt when the oldest was written.
	Through   uuid.UUID
	Messages  []uuid.UUID
	OldestAt  time.Time
	UpdatedAt time.Time
}

// SummaryKey names a conversation of an assistant: a thread, or a channel
// (ThreadRootID zero) for its messages outside threads.
type SummaryKey struct {
	AssistantID  uuid.UUID
	ChannelID    uuid.UUID
	ThreadRootID uuid.UUID
}

// Summaries keeps the summaries; internal/modules/assistant/internal/postgres implements it.
type Summaries interface {
	// Summary is key's summary; found is false without one.
	Summary(ctx context.Context, key SummaryKey) (s Summary, found bool, err error)
	// SaveSummary stores s, unless the stored summary of its conversation
	// no longer covers through after (zero: there was none), as another
	// run extended or a deletion dropped it meanwhile: saved is false then.
	SaveSummary(ctx context.Context, s Summary, after uuid.UUID) (saved bool, err error)
	// PersonSummaries lists a person's summaries of their direct
	// conversations, of channelID or of all of them (zero).
	PersonSummaries(ctx context.Context, personID, channelID uuid.UUID) ([]Summary, error)
	// DeletePersonSummaries deletes them the same way.
	DeletePersonSummaries(ctx context.Context, personID, channelID uuid.UUID) (int, error)
	// DropSummary deletes key's summary.
	DropSummary(ctx context.Context, key SummaryKey) error
	// ForgetMessage deletes the summaries that cover a deleted or edited
	// message; the next answer summarizes what remains.
	ForgetMessage(ctx context.Context, messageID uuid.UUID) (int, error)
	// ExpireSummaries deletes the summaries whose oldest message a
	// retention policy no longer keeps, as chat's ExpireMessages does.
	ExpireSummaries(ctx context.Context, e records.Expiry) (int, error)
}

// NoSummaries keeps none: every answer over its budget summarizes again.
type NoSummaries struct{}

// Summary finds none, so the answer summarizes its history again.
func (NoSummaries) Summary(context.Context, SummaryKey) (Summary, bool, error) {
	return Summary{}, false, nil
}

// SaveSummary keeps nothing.
func (NoSummaries) SaveSummary(context.Context, Summary, uuid.UUID) (bool, error) { return false, nil }

// PersonSummaries finds none.
func (NoSummaries) PersonSummaries(context.Context, uuid.UUID, uuid.UUID) ([]Summary, error) {
	return nil, nil
}

// DeletePersonSummaries has none to delete.
func (NoSummaries) DeletePersonSummaries(context.Context, uuid.UUID, uuid.UUID) (int, error) {
	return 0, nil
}

// DropSummary has none to drop.
func (NoSummaries) DropSummary(context.Context, SummaryKey) error { return nil }

// ForgetMessage has no summary that holds the message.
func (NoSummaries) ForgetMessage(context.Context, uuid.UUID) (int, error) { return 0, nil }

// ExpireSummaries has none to expire.
func (NoSummaries) ExpireSummaries(context.Context, records.Expiry) (int, error) { return 0, nil }
