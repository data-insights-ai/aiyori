// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package emojitest is an in-memory emoji.Store for tests.
package emojitest

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"sync"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji"
)

// Store implements emoji.Store in memory and records the events it
// would write.
type Store struct {
	mu     sync.Mutex
	emoji  map[string]emoji.CustomEmoji // by name
	events []chat.Event
}

// NewStore returns an empty store.
func NewStore() *Store { return &Store{emoji: map[string]emoji.CustomEmoji{}} }

var _ emoji.Store = (*Store)(nil)

// Insert implements emoji.Store.
func (s *Store) Insert(_ context.Context, e emoji.CustomEmoji, room func(total, byCreator int) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, taken := s.emoji[e.Name]; taken {
		return chat.ErrConflict
	}
	byCreator := 0
	for _, other := range s.emoji {
		if other.CreatedBy == e.CreatedBy {
			byCreator++
		}
	}
	if err := room(len(s.emoji), byCreator); err != nil {
		return err
	}
	s.emoji[e.Name] = e
	s.events = append(s.events, changed)
	return nil
}

// ByName implements emoji.Store.
func (s *Store) ByName(_ context.Context, name string) (emoji.CustomEmoji, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.emoji[name]
	if !ok {
		return emoji.CustomEmoji{}, chat.ErrNotFound
	}
	return e, nil
}

// List implements emoji.Store.
func (s *Store) List(_ context.Context) ([]emoji.CustomEmoji, error) {
	return s.where(func(emoji.CustomEmoji) bool { return true }), nil
}

// By implements emoji.Store.
func (s *Store) By(_ context.Context, userID uuid.UUID) ([]emoji.CustomEmoji, error) {
	return s.where(func(e emoji.CustomEmoji) bool { return e.CreatedBy == userID }), nil
}

// Delete implements emoji.Store.
func (s *Store) Delete(_ context.Context, ids []uuid.UUID) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := len(s.emoji)
	maps.DeleteFunc(s.emoji, func(_ string, e emoji.CustomEmoji) bool { return slices.Contains(ids, e.ID) })
	if n -= len(s.emoji); n > 0 {
		s.events = append(s.events, changed)
	}
	return n, nil
}

// Events returns the events written since the last call.
func (s *Store) Events() []chat.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.events
	s.events = nil
	return out
}

// changed is the event every change writes.
var changed = chat.Event{Type: emoji.EventChanged, Topic: chat.PublicChannels}

func (s *Store) where(keep func(emoji.CustomEmoji) bool) []emoji.CustomEmoji {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []emoji.CustomEmoji{}
	for _, e := range slices.SortedFunc(maps.Values(s.emoji), func(a, b emoji.CustomEmoji) int { return cmp.Compare(a.Name, b.Name) }) {
		if keep(e) {
			out = append(out, e)
		}
	}
	return out
}
