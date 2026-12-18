// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chattest

import (
	"context"
	"crypto/sha256"
	"slices"
	"time"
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
	return byVoterAfter(s.data.answers, func(a chat.InteractionAnswer) (uuid.UUID, uuid.UUID) { return a.MessageID, a.UserID },
		messageID, after, limit), nil
}

// byVoterAfter is a page of the items of messageID whose person sorts
// after after, by person: one answer or ballot each.
func byVoterAfter[T any](items []T, key func(T) (message, user uuid.UUID), messageID, after uuid.UUID, limit int) []T {
	var out []T
	for _, x := range items {
		if message, user := key(x); message == messageID && user.Compare(after) > 0 {
			out = append(out, x)
		}
	}
	slices.SortFunc(out, func(a, b T) int { _, ua := key(a); _, ub := key(b); return ua.Compare(ub) })
	return out[:min(limit, len(out))]
}

// DeleteInteraction implements chat.Store.
func (s *Store) DeleteInteraction(_ context.Context, messageID uuid.UUID) error {
	defer s.lock()()
	s.data.answers = slices.DeleteFunc(s.data.answers, func(a chat.InteractionAnswer) bool { return a.MessageID == messageID })
	delete(s.data.interactions, messageID)
	delete(s.data.anonymous, messageID)
	return nil
}

func answerOf(messageID, userID uuid.UUID) func(chat.InteractionAnswer) bool {
	return func(a chat.InteractionAnswer) bool { return a.MessageID == messageID && a.UserID == userID }
}

// InsertPoll implements chat.Store.
func (s *Store) InsertPoll(_ context.Context, p chat.Poll) error {
	defer s.lock()()
	if _, ok := s.data.interactions[p.MessageID]; !ok {
		return chat.ErrNotFound
	}
	if _, ok := s.data.polls[p.MessageID]; ok {
		return chat.ErrConflict
	}
	s.data.polls[p.MessageID] = p
	if p.Anonymous() {
		// Its secret comes with the first vote (FileVote).
		s.data.anonymous[p.MessageID] = anonymousPoll{voters: map[uuid.UUID]bool{}, counters: map[string]int{}, choices: map[[sha256.Size]byte][]string{}}
	}
	return nil
}

// PollsOf implements chat.Store.
func (s *Store) PollsOf(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]chat.Poll, error) {
	defer s.lock()()
	out := map[uuid.UUID]chat.Poll{}
	for _, id := range ids {
		if p, ok := s.data.polls[id]; ok {
			out[id] = p
		}
	}
	return out, nil
}

// PollCounts implements chat.Store.
func (s *Store) PollCounts(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]map[string]int, error) {
	defer s.lock()()
	out := map[uuid.UUID]map[string]int{}
	for _, a := range s.data.answers {
		if _, ok := s.data.polls[a.MessageID]; !ok || !slices.Contains(ids, a.MessageID) {
			continue
		}
		if out[a.MessageID] == nil {
			out[a.MessageID] = map[string]int{}
		}
		for _, v := range a.Values[chat.PollField].Selected {
			out[a.MessageID][v]++
		}
	}
	return out, nil
}

// PollForUpdate implements polls.Store.
func (s *Store) PollForUpdate(_ context.Context, messageID uuid.UUID) (chat.Poll, error) {
	defer s.lock()()
	p, ok := s.data.polls[messageID]
	if !ok {
		return chat.Poll{}, chat.ErrNotFound
	}
	return p, nil
}

// MarkPollClosed implements polls.Store.
func (s *Store) MarkPollClosed(_ context.Context, messageID uuid.UUID, at time.Time) error {
	return s.changePoll(messageID, func(p *chat.Poll) { p.ClosedAt = &at })
}

// MarkPollReminded implements polls.Store.
func (s *Store) MarkPollReminded(_ context.Context, messageID uuid.UUID, at time.Time) error {
	return s.changePoll(messageID, func(p *chat.Poll) { p.RemindedAt = &at })
}

func (s *Store) changePoll(messageID uuid.UUID, change func(*chat.Poll)) error {
	defer s.lock()()
	p, ok := s.data.polls[messageID]
	if !ok {
		return chat.ErrNotFound
	}
	change(&p)
	s.data.polls[messageID] = p
	return nil
}

// DuePolls implements polls.Store.
func (s *Store) DuePolls(_ context.Context, now time.Time, limit int) ([]uuid.UUID, error) {
	defer s.lock()()
	var out []uuid.UUID
	for id, p := range s.data.polls {
		if p.ClosedAt != nil {
			continue
		}
		reminds := p.RemindAt != nil && !now.Before(*p.RemindAt) && p.RemindedAt == nil
		if p.Due(now) || reminds {
			out = append(out, id)
		}
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return out[:min(limit, len(out))], nil
}

// PollsClosedAsForms implements polls.Store.
func (s *Store) PollsClosedAsForms(_ context.Context, limit int) ([]uuid.UUID, error) {
	defer s.lock()()
	var out []uuid.UUID
	for id, p := range s.data.polls {
		if p.ClosedAt == nil && s.data.interactions[id].Closed() {
			out = append(out, id)
		}
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return out[:min(limit, len(out))], nil
}

// PollAbstainers implements polls.Store.
func (s *Store) PollAbstainers(_ context.Context, messageID uuid.UUID) ([]uuid.UUID, error) {
	defer s.lock()()
	m, ok := s.data.messages[messageID]
	if !ok {
		return nil, chat.ErrNotFound
	}
	var out []uuid.UUID
	for key := range s.data.members {
		voted := slices.ContainsFunc(s.data.answers, answerOf(messageID, key[1])) || s.data.anonymous[messageID].voted(key[1])
		if key[0] == m.ChannelID && !voted {
			out = append(out, key[1])
		}
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return out, nil
}

// ReplaceInteractionAnswer implements forms.Store.
func (s *Store) ReplaceInteractionAnswer(_ context.Context, a chat.InteractionAnswer, keep bool) error {
	defer s.lock()()
	n := slices.IndexFunc(s.data.answers, answerOf(a.MessageID, a.UserID))
	if n < 0 {
		s.data.answers = append(s.data.answers, a)
		return nil
	}
	if keep {
		old := s.data.answers[n]
		old.ReplacedAt = a.AnsweredAt
		s.data.kept.answers = append(s.data.kept.answers, old)
	}
	s.data.answers = slices.Delete(s.data.answers, n, n+1)
	s.data.answers = append(s.data.answers, a)
	return nil
}
