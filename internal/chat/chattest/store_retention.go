// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chattest

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
)

// ExpiredRoots implements chat.Store.
func (s *Store) ExpiredRoots(
	_ context.Context, before time.Time, channelID uuid.UUID, held chat.Held, after records.ExpiredRoot, limit int,
) ([]records.ExpiredRoot, error) {
	defer s.lock()()
	var roots []chat.Message
	for _, m := range s.data.messages {
		inScope := channelID == (uuid.UUID{}) || m.ChannelID == channelID
		behind := cmp.Or(m.CreatedAt.Compare(after.CreatedAt), m.ID.Compare(after.ID)) > 0
		if !m.Reply() && behind && m.CreatedAt.Before(before) && inScope && !s.threadHeld(m.ID, held) {
			roots = append(roots, m)
		}
	}
	slices.SortFunc(roots, func(a, b chat.Message) int { return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), a.ID.Compare(b.ID)) })
	ids := make([]records.ExpiredRoot, 0, min(limit, len(roots)))
	for _, m := range roots[:min(limit, len(roots))] {
		ids = append(ids, records.ExpiredRoot{ID: m.ID, ChannelID: m.ChannelID, CreatedAt: m.CreatedAt})
	}
	return ids, nil
}

// DeleteThreads implements chat.Store.
func (s *Store) DeleteThreads(_ context.Context, roots []uuid.UUID, at time.Time) (int, error) {
	defer s.lock()()
	gone := map[uuid.UUID]bool{}
	for id, m := range s.data.messages {
		if slices.Contains(roots, id) || slices.Contains(roots, m.ThreadRootID) {
			gone[id] = true
		}
	}
	for id, a := range s.data.files {
		if gone[a.MessageID] {
			a.MessageID = uuid.UUID{}
			if a.DeletedAt == nil {
				a.DeletedAt = &at
			}
			s.data.files[id] = a
		}
	}
	s.data.reactions = slices.DeleteFunc(s.data.reactions, func(r chat.Reaction) bool { return gone[r.MessageID] })
	s.data.acks = slices.DeleteFunc(s.data.acks, func(a chat.Acknowledgement) bool { return gone[a.MessageID] })
	s.data.answers = slices.DeleteFunc(s.data.answers, func(a chat.InteractionAnswer) bool { return gone[a.MessageID] })
	maps.DeleteFunc(s.data.interactions, func(id uuid.UUID, _ chat.Interaction) bool { return gone[id] })
	maps.DeleteFunc(s.data.anonymous, func(id uuid.UUID, _ anonymousPoll) bool { return gone[id] })
	for key := range s.data.mentions {
		if gone[key[0]] {
			delete(s.data.mentions, key)
		}
	}
	for key := range s.data.saved {
		if gone[key[1]] {
			delete(s.data.saved, key)
		}
	}
	for key := range s.data.threadReads {
		if gone[key[0]] {
			delete(s.data.threadReads, key)
		}
	}
	s.unlinkQuotes(gone)
	for id := range gone {
		s.dropMessage(id)
	}
	return len(gone), nil
}

// MessagesByAuthor implements chat.Store.
func (s *Store) MessagesByAuthor(_ context.Context, authorID, before uuid.UUID, limit int) ([]chat.Message, error) {
	return s.listed(func(m chat.Message) bool { return m.AuthorID == authorID }, limit, -1, before), nil
}

// CommandsByUser implements chat.Store.
func (s *Store) CommandsByUser(_ context.Context, userID, before uuid.UUID, limit int) ([]chat.Message, error) {
	return s.listed(func(m chat.Message) bool { return m.Command != nil && m.Command.UserID == userID }, limit, -1, before), nil
}

// ReactionsByUser implements chat.Store.
func (s *Store) ReactionsByUser(_ context.Context, userID uuid.UUID) ([]chat.Reaction, error) {
	defer s.lock()()
	out := []chat.Reaction{}
	for _, r := range s.data.reactions {
		if r.UserID == userID && !s.data.messages[r.MessageID].Deleted() {
			out = append(out, r)
		}
	}
	// Oldest first, as the postgres store lists them.
	slices.SortStableFunc(out, func(a, b chat.Reaction) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), a.MessageID.Compare(b.MessageID), cmp.Compare(a.Emoji, b.Emoji))
	})
	return out, nil
}

// OwnedChannels implements chat.Store.
func (s *Store) OwnedChannels(_ context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	defer s.lock()()
	var out []uuid.UUID
	for _, m := range s.data.members {
		if m.UserID == userID && m.Role == chat.RoleOwner && s.data.channels[m.ChannelID].Kind != chat.KindDirect {
			out = append(out, m.ChannelID)
		}
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return out, nil
}

// MakeOwner implements chat.Store.
func (s *Store) MakeOwner(_ context.Context, channelID, userID uuid.UUID, at time.Time) error {
	defer s.lock()()
	key := [2]uuid.UUID{channelID, userID}
	m, ok := s.data.members[key]
	if !ok {
		m = chat.Member{ChannelID: channelID, UserID: userID, JoinedAt: at}
	}
	m.Role = chat.RoleOwner
	s.data.members[key] = m
	return nil
}

// ErasePersonal implements chat.Store.
func (s *Store) ErasePersonal(_ context.Context, userID uuid.UUID, held chat.Held) error {
	defer s.lock()()
	eraseMarks(s, &s.data.answers, &s.data.kept.answers, userID, held, func(a chat.InteractionAnswer) (uuid.UUID, uuid.UUID) { return a.UserID, a.MessageID })
	s.eraseVotes(userID, held)
	s.eraseTokens(userID, held)
	keepBallots(&s.data.ballots, &s.data.kept.ballots, func(b chat.SealedBallot) bool {
		return b.UserID == userID && s.covers(s.data.messages[b.MessageID], held)
	})
	s.data.ballots = slices.DeleteFunc(s.data.ballots, func(b chat.SealedBallot) bool { return b.UserID == userID })
	delete(s.data.statuses, userID)
	for key := range s.data.saved {
		if key[0] == userID {
			delete(s.data.saved, key)
		}
	}
	for key := range s.data.threadReads {
		if key[1] == userID {
			delete(s.data.threadReads, key)
		}
	}
	return nil
}

// unlinkQuotes keeps the quotes of gone messages without their link; the
// caller holds the lock.
func (s *Store) unlinkQuotes(gone map[uuid.UUID]bool) {
	for id, m := range s.data.messages {
		if gone[m.Quote.MessageID] {
			m.Quote.MessageID = uuid.UUID{}
			s.data.messages[id] = m
		}
	}
}

// dropMessage deletes a message with its own rows; a relayed one leaves
// its origin, so a later edit from the other side does not post it again.
func (s *Store) dropMessage(id uuid.UUID) {
	if m := s.data.messages[id]; m.Relayed() {
		s.data.expired[[2]uuid.UUID{m.ChannelID, m.Origin.ID}] = true
	}
	delete(s.data.broadcasts, id)
	delete(s.data.pins, id)
	delete(s.data.versions, id)
	delete(s.data.messages, id)
}
