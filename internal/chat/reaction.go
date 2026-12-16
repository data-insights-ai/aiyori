// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// ReactionStore keeps emoji reactions; part of [Store]. What only
// internal/chat/reactions changes is in its own Store.
type ReactionStore interface {
	// InsertReaction stores r; false when the person had reacted so already.
	InsertReaction(ctx context.Context, r Reaction) (bool, error)
	DeleteReactionsOfMessage(ctx context.Context, messageID uuid.UUID) error
	// ReactionsOf returns the reactions to those of ids that have any,
	// oldest first.
	ReactionsOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]Reaction, error)
}

// Reaction is one person's emoji on a message or reply.
type Reaction struct {
	MessageID uuid.UUID
	Emoji     string
	UserID    uuid.UUID
	CreatedAt time.Time
	// WithdrawnAt is when the person took it back from a message a legal
	// hold covers, which keeps it for its export; zero in the chat.
	WithdrawnAt time.Time
}

// ReactionSummary is one emoji on a message: who reacted with it, the
// first first, and whether the caller is among them.
type ReactionSummary struct {
	Emoji   string
	UserIDs []uuid.UUID
	Reacted bool
}

// SummarizeReactions groups reactions, oldest first, by emoji in the
// order each was first used.
func SummarizeReactions(reactions []Reaction, caller uuid.UUID) []ReactionSummary {
	out := []ReactionSummary{}
	at := map[string]int{}
	for _, r := range reactions {
		i, ok := at[r.Emoji]
		if !ok {
			i = len(out)
			at[r.Emoji] = i
			out = append(out, ReactionSummary{Emoji: r.Emoji})
		}
		out[i].UserIDs = append(out[i].UserIDs, r.UserID)
		out[i].Reacted = out[i].Reacted || r.UserID == caller
	}
	return out
}

// withReactions adds their reactions to listed messages that are not
// deleted, as the caller sees them.
func (s *Service) withReactions(ctx context.Context, views []MessageView) error {
	var ids []uuid.UUID
	for i := range views {
		views[i].Reactions = []ReactionSummary{}
		if !views[i].Deleted() {
			ids = append(ids, views[i].ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	reactions, err := s.store.ReactionsOf(ctx, ids)
	if err != nil {
		return err
	}
	var caller uuid.UUID
	if p, err := identity.PrincipalFrom(ctx); err == nil {
		caller = p.UserID
	}
	for i := range views {
		views[i].Reactions = SummarizeReactions(reactions[views[i].ID], caller)
	}
	return nil
}

// ReactionsTo returns the reactions to those of ids that have any, oldest
// first, as the chat shows them, for notify's entry about the reactions
// to a person's message. It checks no caller.
func (s *Service) ReactionsTo(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]Reaction, error) {
	return s.store.ReactionsOf(ctx, ids)
}
