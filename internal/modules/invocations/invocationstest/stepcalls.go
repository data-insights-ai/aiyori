// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocationstest

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// ofStep reports whether a workflow's step made the call with a message.
func ofStep(i invocations.Invocation) bool {
	return i.Trigger == invocations.TriggerWorkflow && i.MessageID != (uuid.UUID{})
}

// stepCalls are the steps' calls that match, oldest first.
func (s *Store) stepCalls(match func(invocations.Invocation) bool) []invocations.Invocation {
	defer s.lock()()
	out := slices.DeleteFunc(slices.Clone(s.data().invocations), func(i invocations.Invocation) bool { return !ofStep(i) || !match(i) })
	slices.SortStableFunc(out, func(a, b invocations.Invocation) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out
}

// StepCalls implements invocations.Store.
func (s *Store) StepCalls(_ context.Context, agent uuid.UUID, since time.Time) ([]invocations.Invocation, error) {
	return s.stepCalls(func(i invocations.Invocation) bool { return i.AgentID == agent && !i.CreatedAt.Before(since) }), nil
}

// StepQuestions implements invocations.Store.
func (s *Store) StepQuestions(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]uuid.UUID, error) {
	out := map[uuid.UUID]uuid.UUID{}
	for _, i := range s.stepCalls(func(i invocations.Invocation) bool { return slices.Contains(ids, i.ID) }) {
		out[i.ID] = i.MessageID
	}
	return out, nil
}

// OpenStepCalls implements invocations.Store.
func (s *Store) OpenStepCalls(_ context.Context, message uuid.UUID) ([]invocations.Invocation, error) {
	return s.stepCalls(func(i invocations.Invocation) bool { return i.MessageID == message && i.Outcome == "" }), nil
}

// AnswerStepCall implements invocations.Store.
func (s *Store) AnswerStepCall(_ context.Context, id, answer uuid.UUID, at time.Time) (bool, error) {
	defer s.lock()()
	d := s.data()
	for i, inv := range d.invocations {
		if inv.ID == id && inv.Outcome == "" {
			d.invocations[i].AnswerID, d.invocations[i].Outcome, d.invocations[i].ClosedAt = answer, invocations.OutcomeAnswered, at
			return true, nil
		}
	}
	return false, nil
}

// AnswerTo implements invocations.Store.
func (s *Store) AnswerTo(_ context.Context, agent, channel, reply uuid.UUID, since time.Time) (uuid.UUID, error) {
	defer s.lock()()
	for _, i := range s.data().invocations {
		if i.AgentID == agent && i.ChannelID == channel && i.ReplyID == reply && !i.CreatedAt.Before(since) && i.AnswerID != (uuid.UUID{}) {
			return i.AnswerID, nil
		}
	}
	return uuid.UUID{}, nil
}

// LockStepCalls implements invocations.Store, as LockRules; StepLocks are
// those taken.
func (s *Store) LockStepCalls(_ context.Context, agent uuid.UUID) error {
	defer s.lock()()
	s.data().stepLocks = append(s.data().stepLocks, agent)
	return nil
}

// StepLocks are the agents whose steps' lock was taken, in order.
func (s *Store) StepLocks() []uuid.UUID {
	defer s.lock()()
	return slices.Clone(s.data().stepLocks)
}

// LapseStepCalls implements invocations.Store.
func (s *Store) LapseStepCalls(_ context.Context, before, at time.Time) ([]uuid.UUID, error) {
	defer s.lock()()
	d := s.data()
	var closed []uuid.UUID
	for i, inv := range d.invocations {
		if ofStep(inv) && inv.Member && inv.Outcome == "" && inv.CreatedAt.Before(before) {
			d.invocations[i].Outcome, d.invocations[i].ClosedAt = invocations.OutcomeTimedOut, at
			closed = append(closed, inv.ID)
		}
	}
	return closed, nil
}
