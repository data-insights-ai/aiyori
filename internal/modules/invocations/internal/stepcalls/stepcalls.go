// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package stepcalls are the calls a workflow's agent step makes of an
// agent that runs outside (docs/explanation/agents.md, "A workflow's
// step"): the step's message asks, as a mention does, and the call stays
// open while the step waits, for a member too, whose other deliveries
// close once they arrived. A member answers with its next message in the
// question's thread, any other agent under the call's reply id.
package stepcalls

import (
	"cmp"
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/calllog"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/handles"
)

// kept is how far back a call that may still matter was made: past the
// longest wait of a step, with a day for a job that comes late.
const kept = handles.StepLifetime + 24*time.Hour

// Store reads and closes the steps' calls: those of trigger workflow that
// a message asked. A hosted agent's step asks without a message.
type Store interface {
	// StepCalls are the calls of agent made since, oldest first.
	StepCalls(ctx context.Context, agent uuid.UUID, since time.Time) ([]calllog.Invocation, error)
	// OpenStepCalls are the open calls the message asked.
	OpenStepCalls(ctx context.Context, message uuid.UUID) ([]calllog.Invocation, error)
	// AnswerStepCall closes an open call as answered by the message reply;
	// false when it was closed.
	AnswerStepCall(ctx context.Context, id, reply uuid.UUID, at time.Time) (bool, error)
	// LapseStepCalls closes as timedOut the members' open calls made
	// before.
	LapseStepCalls(ctx context.Context, before, at time.Time) ([]uuid.UUID, error)
}

// Ports are what the steps' calls need.
type Ports struct {
	Store Store
	// Close closes an open call with outcome and ends its read handle.
	Close func(ctx context.Context, id uuid.UUID, outcome calllog.Outcome) error
	Now   func() time.Time
}

// Service reads, answers and ends the steps' calls.
type Service struct {
	p Ports
}

// New returns the service on p.
func New(p Ports) *Service { return &Service{p: p} }

// Of is the call of agent that the step's message asked; false for none.
func (s *Service) Of(ctx context.Context, agent, message uuid.UUID) (calllog.Invocation, bool, error) {
	calls, err := s.p.Store.StepCalls(ctx, agent, s.p.Now().Add(-kept))
	if err != nil {
		return calllog.Invocation{}, false, err
	}
	for _, c := range calls {
		if c.MessageID == message {
			return c, true, nil
		}
	}
	return calllog.Invocation{}, false, nil
}

// Posted is a message an agent posted: in the thread of Thread, zero for
// one at the top of its conversation.
type Posted struct {
	Agent, Channel, Thread, Message uuid.UUID
}

// AnsweredBy is the call the message p answers, or answered already (its
// reply): for a member the oldest open one whose question is in p's
// thread or started it. A message at the top answers a question at the
// top only in a direct conversation, which the caller checks. False when
// it answers none.
func (s *Service) AnsweredBy(ctx context.Context, p Posted) (calllog.Invocation, bool, error) {
	calls, err := s.p.Store.StepCalls(ctx, p.Agent, s.p.Now().Add(-kept))
	if err != nil {
		return calllog.Invocation{}, false, err
	}
	var answers calllog.Invocation
	for _, c := range calls {
		if c.ReplyID == p.Message && c.Outcome == calllog.OutcomeAnswered {
			return c, true, nil
		}
		if answers.ID == (uuid.UUID{}) && c.Member && c.Outcome == "" && c.ChannelID == p.Channel &&
			p.Message.Compare(c.MessageID) > 0 && inThread(c, p.Thread) {
			answers = c
		}
	}
	return answers, answers.ID != (uuid.UUID{}), nil
}

// inThread reports whether a message in thread (zero for the top) is
// where the question of c is answered.
func inThread(c calllog.Invocation, thread uuid.UUID) bool {
	if thread == (uuid.UUID{}) {
		return c.ThreadRootID == thread
	}
	return thread == cmp.Or(c.ThreadRootID, c.MessageID)
}

// Answer closes the member's open call id as answered by the message
// reply.
func (s *Service) Answer(ctx context.Context, id, reply uuid.UUID) error {
	_, err := s.p.Store.AnswerStepCall(ctx, id, reply, s.p.Now())
	return err
}

// Asked is the member agent's open call the message asked, which its
// webhook is told; false for none.
func (s *Service) Asked(ctx context.Context, agent, message uuid.UUID) (calllog.Invocation, bool, error) {
	calls, err := s.p.Store.OpenStepCalls(ctx, message)
	if err != nil {
		return calllog.Invocation{}, false, err
	}
	for _, c := range calls {
		if c.AgentID == agent && c.Member {
			return c, true, nil
		}
	}
	return calllog.Invocation{}, false, nil
}

// End closes with outcome the open calls the message asked, once nothing
// waits for them, and says whether there was one: a late answer of an
// agent that is no member is then refused, a member's stays a message.
func (s *Service) End(ctx context.Context, message uuid.UUID, outcome calllog.Outcome) (bool, error) {
	calls, err := s.p.Store.OpenStepCalls(ctx, message)
	if err != nil {
		return false, err
	}
	for _, c := range calls {
		if err := s.p.Close(ctx, c.ID, outcome); err != nil {
			return false, err
		}
	}
	return len(calls) > 0, nil
}

// Lapse closes as timedOut the members' calls past the longest wait of a
// step, whose run went without ending them. Any other agent's ends with
// its read handle.
func (s *Service) Lapse(ctx context.Context) error {
	now := s.p.Now()
	_, err := s.p.Store.LapseStepCalls(ctx, now.Add(-kept), now)
	return err
}
