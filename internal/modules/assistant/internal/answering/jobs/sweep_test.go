// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package jobs

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/answers"
)

type stale struct {
	open   []answers.OpenAnswer
	before time.Time
}

func (s *stale) StaleAnswers(_ context.Context, t time.Time) ([]answers.OpenAnswer, error) {
	s.before = t
	return s.open, nil
}

type live map[uuid.UUID]bool

func (l live) Live(context.Context, []uuid.UUID) (map[uuid.UUID]bool, error) { return l, nil }

func TestTheSweepClosesOldAnswersNoJobWorksOn(t *testing.T) {
	waiting, lost := uuid.NewV7(), uuid.NewV7()
	now := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	found := &stale{open: []answers.OpenAnswer{{ReplyID: waiting}, {ReplyID: lost}}}
	answers := &answerer{}
	s := Sweeper{Stale: found, Live: live{waiting: true}, Answers: answers, After: 12 * time.Minute, Now: func() time.Time { return now }}
	n, err := s.Sweep(t.Context())
	if err != nil || n != 1 || answers.abandoned != 1 {
		t.Errorf("closed %d (%d abandoned), %v", n, answers.abandoned, err)
	}
	if !found.before.Equal(now.Add(-12 * time.Minute)) {
		t.Errorf("looked for answers opened before %v", found.before)
	}
	if got := StaleAfter(3 * time.Minute); got != 12*time.Minute {
		t.Errorf("stale after %v", got)
	}
}
