// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chattest

import (
	"context"
	"errors"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/answers"
)

// SetAnswer implements chat.Store.
func (s *Store) SetAnswer(_ context.Context, id uuid.UUID, a chat.Answer) error {
	defer s.lock()()
	m, ok := s.data.messages[id]
	if !ok {
		return chat.ErrNotFound
	}
	m.Answer.State, m.Answer.Problem, m.Answer.WaitingFor, m.Answer.Place, m.Answer.ClosedAt = a.State, a.Problem, a.WaitingFor, a.Place, a.ClosedAt
	s.data.messages[id] = m
	return nil
}

// HoldAnswer implements answers.Store.
func (s *Store) HoldAnswer(_ context.Context, id, forID uuid.UUID) error {
	defer s.lock()()
	m, ok := s.data.messages[id]
	if !ok {
		return chat.ErrNotFound
	}
	m.Answer.HeldFor = forID
	s.data.messages[id] = m
	return nil
}

// PutFirstVersion implements chat.Store.
func (s *Store) PutFirstVersion(_ context.Context, v chat.Version) error {
	defer s.lock()()
	versions := s.data.versions[v.MessageID]
	if i := slices.IndexFunc(versions, func(old chat.Version) bool { return old.Number == 1 }); i >= 0 {
		versions[i].Markdown = v.Markdown
		return nil
	}
	s.data.versions[v.MessageID] = append(versions, v)
	return nil
}

// EnqueueAnswer implements chat.Store; the jobs count once InTx commits.
func (s *Store) EnqueueAnswer(_ context.Context, j chat.AnswerJob) error {
	if !s.inTx {
		return errors.New("chattest: EnqueueAnswer outside InTx")
	}
	s.data.jobs = append(s.data.jobs, j)
	return nil
}

// Jobs returns the committed answer jobs and forgets them.
func (s *Store) Jobs() []chat.AnswerJob {
	defer s.lock()()
	out := s.data.jobs
	s.data.jobs = nil
	return out
}

// OpenAnswersBefore implements chat.Store.
func (s *Store) OpenAnswersBefore(_ context.Context, t time.Time, limit int) ([]answers.OpenAnswer, error) {
	defer s.lock()()
	var open []chat.Message
	for _, m := range s.data.messages {
		if (m.Answer.State == chat.AnswerQueued || m.Answer.State == chat.AnswerWriting) && !m.Deleted() && m.CreatedAt.Before(t) {
			open = append(open, m)
		}
	}
	slices.SortFunc(open, func(a, b chat.Message) int { return a.CreatedAt.Compare(b.CreatedAt) })
	out := make([]answers.OpenAnswer, 0, min(limit, len(open)))
	for _, m := range open[:min(limit, len(open))] {
		out = append(out, answers.OpenAnswer{ReplyID: m.ID, AssistantID: m.AuthorID})
	}
	return out, nil
}

// EnqueueObserve implements chat.Store; the jobs count once InTx commits.
func (s *Store) EnqueueObserve(_ context.Context, j chat.ObserveJob) error {
	if !s.inTx {
		return errors.New("chattest: EnqueueObserve outside InTx")
	}
	s.data.observed = append(s.data.observed, j)
	return nil
}

// Observed returns the committed observe jobs and forgets them.
func (s *Store) Observed() []chat.ObserveJob {
	defer s.lock()()
	out := s.data.observed
	s.data.observed = nil
	return out
}

// PlaceAnswer implements chat.Store.
func (s *Store) PlaceAnswer(_ context.Context, id uuid.UUID, place int) (bool, error) {
	defer s.lock()()
	m, ok := s.data.messages[id]
	if !ok || m.Answer.State != chat.AnswerWaiting || m.Answer.WaitingFor != chat.WaitingSandbox || m.Deleted() {
		return false, nil
	}
	m.Answer.Place = place
	s.data.messages[id] = m
	return true, nil
}

// StopAnswer implements chat.Store.
func (s *Store) StopAnswer(_ context.Context, id uuid.UUID, problem chat.AnswerProblem, by uuid.UUID, at time.Time) error {
	defer s.lock()()
	m, ok := s.data.messages[id]
	if !ok {
		return chat.ErrNotFound
	}
	m.Answer.State, m.Answer.Problem, m.Answer.WaitingFor, m.Answer.Place = chat.AnswerFailed, problem, "", 0
	m.Answer.ClosedAt, m.Answer.StoppedBy = at, by
	s.data.messages[id] = m
	return nil
}

// SetAnswerSteps implements chat.Store.
func (s *Store) SetAnswerSteps(_ context.Context, id uuid.UUID, steps []chat.AnswerStep) error {
	defer s.lock()()
	m, ok := s.data.messages[id]
	if !ok {
		return chat.ErrNotFound
	}
	m.Answer.Steps = slices.Clone(steps)
	s.data.messages[id] = m
	return nil
}

// EnqueueStop implements chat.Store; the jobs count once InTx commits.
func (s *Store) EnqueueStop(_ context.Context, j answers.StopJob) error {
	if !s.inTx {
		return errors.New("chattest: EnqueueStop outside InTx")
	}
	s.data.stops = append(s.data.stops, j)
	return nil
}

// Stops returns the committed stop jobs and forgets them.
func (s *Store) Stops() []answers.StopJob {
	defer s.lock()()
	out := s.data.stops
	s.data.stops = nil
	return out
}

// AnswersIn implements chat.Store.
func (s *Store) AnswersIn(_ context.Context, channelID, authorID uuid.UUID) (bool, error) {
	defer s.lock()()
	for _, m := range s.data.messages {
		_, member := s.data.members[[2]uuid.UUID{channelID, m.Answer.For}]
		if m.ChannelID == channelID && m.AuthorID == authorID && m.Answer.Open() && !m.Deleted() && member {
			return true, nil
		}
	}
	return false, nil
}
