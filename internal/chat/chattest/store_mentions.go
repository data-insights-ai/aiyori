// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chattest

import (
	"context"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// InsertMentions implements chat.Store.
func (s *Store) InsertMentions(_ context.Context, m chat.Message, userIDs []uuid.UUID) error {
	defer s.lock()()
	for _, id := range userIDs {
		s.data.mentions[[2]uuid.UUID{m.ID, id}] = m.ChannelID
	}
	return nil
}

// MentionsOfMessage implements chat.Store.
func (s *Store) MentionsOfMessage(_ context.Context, messageID uuid.UUID) ([]uuid.UUID, error) {
	defer s.lock()()
	var out []uuid.UUID
	for key := range s.data.mentions {
		if key[0] == messageID {
			out = append(out, key[1])
		}
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return out, nil
}

// DeleteMentions implements chat.Store.
func (s *Store) DeleteMentions(_ context.Context, messageID uuid.UUID, userIDs []uuid.UUID) error {
	defer s.lock()()
	for _, id := range userIDs {
		delete(s.data.mentions, [2]uuid.UUID{messageID, id})
	}
	return nil
}

// BroadcastOf implements chat.Store.
func (s *Store) BroadcastOf(_ context.Context, messageID uuid.UUID) (chat.Broadcast, error) {
	defer s.lock()()
	return s.data.broadcasts[messageID], nil
}

// SetBroadcast implements chat.Store.
func (s *Store) SetBroadcast(_ context.Context, m chat.Message, b chat.Broadcast) error {
	defer s.lock()()
	if b == "" {
		delete(s.data.broadcasts, m.ID)
	} else {
		s.data.broadcasts[m.ID] = b
	}
	return nil
}

// mentionsAfterRead counts the messages shown in the channel after a
// member's read position, from others and not deleted, that mention them,
// or with broadcasts those that mention the whole channel and not them, as
// the postgres query does.
func (s *Store) mentionsAfterRead(key [2]uuid.UUID, broadcasts bool) int {
	n := 0
	for id, m := range s.data.messages {
		_, person := s.data.mentions[[2]uuid.UUID{id, key[1]}]
		_, all := s.data.broadcasts[id]
		if (person != broadcasts && (person || all)) && m.ChannelID == key[0] && news(m, s.data.reads[key], s.data.readAt[key]) &&
			m.AuthorID != key[1] && !m.Deleted() && (!m.Reply() || m.AlsoInChannel) {
			n++
		}
	}
	return min(n, chat.MaxUnread)
}
