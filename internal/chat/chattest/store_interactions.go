// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chattest

import (
	"context"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// InsertInteraction implements chat.Store.
func (s *Store) InsertInteraction(_ context.Context, i chat.Interaction) error {
	defer s.lock()()
	if _, ok := s.data.interactions[i.MessageID]; ok {
		return chat.ErrConflict
	}
	s.data.interactions[i.MessageID] = i
	return nil
}

// InteractionForUpdate implements chat.Store.
func (s *Store) InteractionForUpdate(_ context.Context, messageID uuid.UUID) (chat.Interaction, error) {
	defer s.lock()()
	i, ok := s.data.interactions[messageID]
	if !ok {
		return chat.Interaction{}, chat.ErrNotFound
	}
	return i, nil
}

// UpdateInteraction implements chat.Store.
func (s *Store) UpdateInteraction(_ context.Context, i chat.Interaction) error {
	defer s.lock()()
	old, ok := s.data.interactions[i.MessageID]
	if !ok {
		return chat.ErrNotFound
	}
	i.PerPerson = old.PerPerson
	s.data.interactions[i.MessageID] = i
	return nil
}

// InteractionsOf implements chat.Store.
func (s *Store) InteractionsOf(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]chat.Interaction, error) {
	defer s.lock()()
	out := map[uuid.UUID]chat.Interaction{}
	for _, id := range ids {
		if i, ok := s.data.interactions[id]; ok {
			out[id] = i
		}
	}
	return out, nil
}

// InsertInteractionAnswer implements chat.Store.
func (s *Store) InsertInteractionAnswer(_ context.Context, a chat.InteractionAnswer) (bool, error) {
	defer s.lock()()
	if slices.ContainsFunc(s.data.answers, answerOf(a.MessageID, a.UserID)) {
		return false, nil
	}
	s.data.answers = append(s.data.answers, a)
	return true, nil
}

// AnswerSummaries implements chat.Store.
func (s *Store) AnswerSummaries(_ context.Context, ids []uuid.UUID, caller uuid.UUID) (map[uuid.UUID]chat.AnswerSummary, error) {
	defer s.lock()()
	out := map[uuid.UUID]chat.AnswerSummary{}
	for _, a := range s.data.answers {
		if !slices.Contains(ids, a.MessageID) {
			continue
		}
		sum := out[a.MessageID]
		sum.Count++
		last := a
		last.Values = nil
		sum.Last = &last
		if a.UserID == caller {
			mine := a
			sum.Mine = &mine
		}
		out[a.MessageID] = sum
	}
	return out, nil
}

// InteractionAnswerOf implements chat.Store.
func (s *Store) InteractionAnswerOf(_ context.Context, messageID, userID uuid.UUID) (chat.InteractionAnswer, error) {
	defer s.lock()()
	n := slices.IndexFunc(s.data.answers, answerOf(messageID, userID))
	if n < 0 {
		return chat.InteractionAnswer{}, chat.ErrNotFound
	}
	return s.data.answers[n], nil
}

// InteractionAnswers implements chat.Store.
func (s *Store) InteractionAnswers(_ context.Context, messageID, after uuid.UUID, limit int) ([]chat.InteractionAnswer, error) {
	defer s.lock()()
	var out []chat.InteractionAnswer
	for _, a := range s.data.answers {
		if a.MessageID == messageID && a.UserID.Compare(after) > 0 {
			out = append(out, a)
		}
	}
	slices.SortFunc(out, func(a, b chat.InteractionAnswer) int { return a.UserID.Compare(b.UserID) })
	return out[:min(limit, len(out))], nil
}

// DeleteInteraction implements chat.Store.
func (s *Store) DeleteInteraction(_ context.Context, messageID uuid.UUID) error {
	defer s.lock()()
	s.data.answers = slices.DeleteFunc(s.data.answers, func(a chat.InteractionAnswer) bool { return a.MessageID == messageID })
	delete(s.data.interactions, messageID)
	return nil
}

func answerOf(messageID, userID uuid.UUID) func(chat.InteractionAnswer) bool {
	return func(a chat.InteractionAnswer) bool { return a.MessageID == messageID && a.UserID == userID }
}
