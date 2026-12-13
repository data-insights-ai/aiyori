// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package embeddings

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/runtime/v2/concurrency"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// searchWaiters is how many searches through the API wait for their
// vector at once in this process, one of them per person: each holds a
// connection of the api's Redis pool in BLPOP for up to the wait, so they
// are bounded well below its size. A search past them finds by words
// (rateLimited) without relaying its question.
const searchWaiters = 4

// Search is the workspace search of the API (searchWorkspace)
// in serve: the question goes to the work role to be embedded, paid on
// the person's side and counted against SearchesPerHour, and the search
// runs as the caller with its vector, or by words alone when there is
// none: the search is off, billing refused, the hour is used up, the
// person's previous search still waits (searchWaiters), or the vector did
// not come within the wait.
type Search struct {
	settings SearchSettings
	search   runs.Searcher
	relay    QueryRelay
	queue    QuestionQueue
	wait     time.Duration
	waiters  *concurrency.KeyedSlots[uuid.UUID]
}

// NewSearch returns the search; wait 0 is DefaultSearchWait.
func NewSearch(settings SearchSettings, search runs.Searcher, relay QueryRelay, queue QuestionQueue, wait time.Duration) *Search {
	if wait <= 0 {
		wait = DefaultSearchWait
	}
	return &Search{settings: settings, search: search, relay: relay, queue: queue, wait: wait, waiters: concurrency.NewKeyedSlots[uuid.UUID](searchWaiters, 1)}
}

// Search finds the messages that answer q for the caller, at most limit.
func (s *Search) Search(ctx context.Context, q string, limit int) (search.WorkspacePage, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return search.WorkspacePage{}, err
	}
	text, err := search.QuestionText(q)
	if err != nil {
		return search.WorkspacePage{}, err
	}
	query := search.WorkspaceQuery{Q: q, Limit: limit}
	var problem chat.AnswerProblem
	if text != "" {
		v, err := s.embedded(ctx, p.UserID, text)
		if err != nil {
			return search.WorkspacePage{}, err
		}
		problem = v.Problem
		if problem == "" {
			query.Vector, query.Model = v.Vector, v.Model.Ref()
		}
	}
	page, err := s.search.SearchWorkspace(ctx, query)
	if err != nil {
		return search.WorkspacePage{}, err
	}
	return search.WorkspacePage{SearchPage: page, ByMeaning: query.Vector != nil, Problem: problem}, nil
}

// embedded asks the work role for the vector of text and waits for it.
func (s *Search) embedded(ctx context.Context, personID uuid.UUID, text string) (RelayedVector, error) {
	m, err := s.settings.CurrentSearchModel(ctx)
	if err != nil {
		return RelayedVector{}, err
	}
	if !m.On() {
		return RelayedVector{Problem: ProblemSearchOff}, nil
	}
	release, ok := s.waiters.TryAcquire(personID)
	if !ok {
		return RelayedVector{Problem: chat.ProblemRateLimited}, nil
	}
	defer release()
	id := uuid.NewV7()
	if err := s.relay.Ask(ctx, id, RelayedQuestion{PersonID: personID, Text: text}, s.wait); err != nil {
		return RelayedVector{}, err
	}
	if err := s.queue.EnqueueQuestion(ctx, id); err != nil {
		return RelayedVector{}, err
	}
	v, err := s.relay.Await(ctx, id, s.wait)
	if errors.Is(err, assistant.ErrNotFound) {
		return RelayedVector{Problem: chat.ProblemUnavailable}, nil
	}
	return v, err
}

// AnswerQuestion embeds a relayed question in the work role, as the
// person's own use (paid on the personal side, counted against
// SearchesPerHour), and replies with its vector or its problem. One
// whose question is gone (taken, or its search stopped waiting) is left
// alone.
func (w *Service) AnswerQuestion(ctx context.Context, id uuid.UUID) error {
	q, err := w.relay.Take(ctx, id)
	if errors.Is(err, assistant.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	vector, m, problem, err := w.Question(ctx, Question{Text: q.Text, PersonID: q.PersonID, Trigger: runs.TriggerCommand, Hourly: true})
	if err != nil {
		problem = chat.ProblemFailed
	}
	return w.relay.Reply(ctx, id, RelayedVector{Vector: vector, Model: m, Problem: problem}, w.wait)
}

// Timeout is how long a question's job may take: its call.
func (w *Service) Timeout() time.Duration { return w.limits.RunTimeout }
