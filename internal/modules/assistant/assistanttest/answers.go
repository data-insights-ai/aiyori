// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistanttest

import (
	"context"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// Answers is assistant.CommandAnswers in memory: an answer expires Keep
// after its last write, on the clock Now, as Redis expires it.
type Answers struct {
	mu   sync.Mutex
	Keep time.Duration
	Now  func() time.Time
	// DeleteErr, when set, refuses every delete.
	DeleteErr error
	answers   map[uuid.UUID]keptAnswer
}

type keptAnswer struct {
	answer assistant.CommandAnswer
	until  time.Time
}

// NewAnswers returns answers kept for keep on the clock now.
func NewAnswers(keep time.Duration, now func() time.Time) *Answers {
	return &Answers{Keep: keep, Now: now, answers: map[uuid.UUID]keptAnswer{}}
}

// PutAnswer implements assistant.CommandAnswers.
func (a *Answers) PutAnswer(_ context.Context, in assistant.CommandAnswer) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.answers[in.ID] = keptAnswer{answer: in, until: a.Now().Add(a.Keep)}
	return nil
}

// UpdateAnswer implements assistant.CommandAnswers.
func (a *Answers) UpdateAnswer(_ context.Context, in assistant.CommandAnswer) (bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if k, ok := a.answers[in.ID]; !ok || !a.Now().Before(k.until) {
		return false, nil
	}
	a.answers[in.ID] = keptAnswer{answer: in, until: a.Now().Add(a.Keep)}
	return true, nil
}

// Answer implements assistant.CommandAnswers.
func (a *Answers) Answer(_ context.Context, id uuid.UUID) (assistant.CommandAnswer, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	k, ok := a.answers[id]
	if !ok || !a.Now().Before(k.until) {
		return assistant.CommandAnswer{}, assistant.ErrNotFound
	}
	return k.answer, nil
}

// DeleteAnswer implements assistant.CommandAnswers.
func (a *Answers) DeleteAnswer(_ context.Context, id uuid.UUID) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.DeleteErr != nil {
		return a.DeleteErr
	}
	delete(a.answers, id)
	return nil
}

// Told is an event a Live sent: whose browsers, which answer.
type Told struct{ UserID, AnswerID uuid.UUID }

// Live is assistant.Live that keeps what it was told. Each, when set,
// runs on every event, as a browser that fetches the answer then would.
type Live struct {
	mu   sync.Mutex
	told []Told
	Each func(Told)
}

// CommandAnswerUpdated implements assistant.Live.
func (l *Live) CommandAnswerUpdated(_ context.Context, userID, answerID uuid.UUID) error {
	l.mu.Lock()
	l.told = append(l.told, Told{UserID: userID, AnswerID: answerID})
	each := l.Each
	l.mu.Unlock()
	if each != nil {
		each(Told{UserID: userID, AnswerID: answerID})
	}
	return nil
}

// Told returns the events in the order they were sent.
func (l *Live) Told() []Told {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]Told(nil), l.told...)
}

// Queue is assistant.CommandQueue that keeps the runs it was handed, for
// a test to answer them; Err, when set, refuses each.
type Queue struct {
	mu   sync.Mutex
	runs []uuid.UUID
	Err  error
}

// EnqueueCommand implements assistant.CommandQueue.
func (q *Queue) EnqueueCommand(_ context.Context, runID uuid.UUID) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.Err != nil {
		return q.Err
	}
	q.runs = append(q.runs, runID)
	return nil
}

// Take returns the runs handed so far and forgets them.
func (q *Queue) Take() []uuid.UUID {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := q.runs
	q.runs = nil
	return out
}
