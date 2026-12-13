// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chattest

import (
	"context"
	"maps"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// MessageByOrigin implements chat.Store.
func (s *Store) MessageByOrigin(_ context.Context, channelID, originID uuid.UUID) (chat.Message, error) {
	defer s.lock()()
	for _, m := range s.data.messages {
		if m.ChannelID == channelID && m.Relayed() && m.Origin.ID == originID {
			return m, nil
		}
	}
	return chat.Message{}, chat.ErrNotFound
}

// ForgetOriginAuthor implements chat.Store.
func (s *Store) ForgetOriginAuthor(_ context.Context, channelID, authorID, originAuthorID uuid.UUID) (int64, error) {
	defer s.lock()()
	var n int64
	for id, m := range s.data.messages {
		if m.ChannelID == channelID && m.AuthorID == authorID && m.Relayed() && m.Origin.AuthorID == originAuthorID {
			m.Origin.AuthorID, m.Origin.AuthorName = uuid.UUID{}, ""
			s.data.messages[id] = m
			n++
		}
	}
	return n, nil
}

// SetOriginChangedAt implements chat.Store.
func (s *Store) SetOriginChangedAt(_ context.Context, messageID uuid.UUID, at time.Time) error {
	defer s.lock()()
	if m, ok := s.data.messages[messageID]; ok && m.Relayed() {
		m.Origin.ChangedAt = at
		s.data.messages[messageID] = m
	}
	return nil
}

// OriginExpired implements chat.Store.
func (s *Store) OriginExpired(_ context.Context, channelID, originID uuid.UUID) (bool, error) {
	defer s.lock()()
	return s.data.expired[[2]uuid.UUID{channelID, originID}], nil
}

// DeleteExpiredOrigins implements chat.Store.
func (s *Store) DeleteExpiredOrigins(_ context.Context, channelID uuid.UUID) error {
	defer s.lock()()
	maps.DeleteFunc(s.data.expired, func(key [2]uuid.UUID, _ bool) bool { return key[0] == channelID })
	return nil
}

// NewestImportedBefore implements chat.ImportedStore.
func (s *Store) NewestImportedBefore(_ context.Context, channelID, before uuid.UUID) (uuid.UUID, bool, error) {
	got := s.listed(func(m chat.Message) bool { return inList(channelID)(m) && m.Imported }, 1, -1, before)
	if len(got) == 0 {
		return uuid.UUID{}, false, nil
	}
	return got[0].ID, true, nil
}

// FirstNotImportedAfter implements chat.ImportedStore.
func (s *Store) FirstNotImportedAfter(_ context.Context, channelID, after uuid.UUID) (uuid.UUID, bool, error) {
	got := s.listed(func(m chat.Message) bool { return inList(channelID)(m) && !m.Imported && !m.Deleted() }, 1, 1, after)
	if len(got) == 0 {
		return uuid.UUID{}, false, nil
	}
	return got[0].ID, true, nil
}

// SetNoPreviews implements chat.Store.
func (s *Store) SetNoPreviews(_ context.Context, messageID uuid.UUID, off bool) error {
	defer s.lock()()
	if m, ok := s.data.messages[messageID]; ok {
		m.NoPreviews = off
		s.data.messages[messageID] = m
	}
	return nil
}
