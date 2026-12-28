// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package stepcalls are the calls a workflow's agent step makes of an
// agent that runs outside (docs/explanation/agents.md, "A workflow's
// step"): the step's message asks, as a mention does, and the call stays
// open while the step waits, for a member too, whose other deliveries
// close once they arrived. A member answers with its next message in the
// question's thread, or names the call's reply id; any other agent answers
// under that id.
package stepcalls

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/calllog"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/handles"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/refusals"
)

// Kept is how far back a call that may still matter was made: past the
// longest wait of a step, with a day for a job that comes late.
const Kept = handles.StepLifetime + 24*time.Hour

// Store reads and closes the steps' calls: those of trigger workflow that
// a message asked. A hosted agent's step asks without a message.
type Store interface {
	// Invocation is a call by its id; ErrNotFound for none.
	Invocation(ctx context.Context, id uuid.UUID) (calllog.Invocation, error)
	// StepCalls are the calls of agent made since, oldest first.
	StepCalls(ctx context.Context, agent uuid.UUID, since time.Time) ([]calllog.Invocation, error)
	// StepQuestions are the messages that asked the calls ids, by call; a
	// call that is no step's is left out.
	StepQuestions(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]uuid.UUID, error)
	// OpenStepCalls are the open calls the message asked.
	OpenStepCalls(ctx context.Context, message uuid.UUID) ([]calllog.Invocation, error)
	// AnswerStepCall closes an open call as answered by the message answer;
	// false when it was closed.
	AnswerStepCall(ctx context.Context, id, answer uuid.UUID, at time.Time) (bool, error)
	// AnswerTo is the message that answered the agent's call in channel, made
	// since, whose reply is reply (AnswerID); zero for none.
	AnswerTo(ctx context.Context, agent, channel, reply uuid.UUID, since time.Time) (uuid.UUID, error)
	// LockStepCalls has the steps that ask agent a member decide one after
	// the other (Taken), until the transaction ends. It is a lock of its
	// own, which a message takes for one agent and before any of the rules'
	// (revoke.RuleLock; chat/answers.Open), so no two wait on each other.
	LockStepCalls(ctx context.Context, agent uuid.UUID) error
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

// Of is the step's call id, which is the step's effect; false for none.
func (s *Service) Of(ctx context.Context, id uuid.UUID) (calllog.Invocation, bool, error) {
	c, err := s.p.Store.Invocation(ctx, id)
	if errors.Is(err, refusals.ErrNotFound) {
		return calllog.Invocation{}, false, nil
	}
	return c, err == nil, err
}

// Taken reports whether a member's answer in thread (zero for the top) of
// the channel could be meant for another of the agent's calls, so a step
// asks nothing there. In a thread that is a question without an answer,
// open or given up: a late answer to it would pass for this one's. The
// top answers only in a direct conversation, and there one open question
// at a time; a question elsewhere at the top starts a thread of its own.
func Taken(calls []calllog.Invocation, channel, thread uuid.UUID, direct bool) bool {
	if thread == (uuid.UUID{}) && !direct {
		return false
	}
	return slices.ContainsFunc(calls, func(c calllog.Invocation) bool {
		late := thread != (uuid.UUID{}) && (c.Outcome == calllog.OutcomeTimedOut || c.Outcome == calllog.OutcomeStopped)
		return c.Member && c.ChannelID == channel && (c.Outcome == "" || late) && inThread(c, thread)
	})
}

// Posted is a message an agent posted: in the thread of Thread, zero for
// one at the top of its conversation.
type Posted struct {
	Agent, Channel, Thread, Message uuid.UUID
}

// AnsweredBy is the call the message p answers, or answered already (its
// reply): the open one whose reply p is, else for a member the open one
// whose question is in p's thread or started it, of which there is one
// (Taken). A message at the top answers a question at the top only in a
// direct conversation, which the caller checks. False when it answers
// none.
func (s *Service) AnsweredBy(ctx context.Context, p Posted) (calllog.Invocation, bool, error) {
	calls, err := s.p.Store.StepCalls(ctx, p.Agent, s.p.Now().Add(-Kept))
	if err != nil {
		return calllog.Invocation{}, false, err
	}
	if i := slices.IndexFunc(calls, func(c calllog.Invocation) bool { return c.ReplyID == p.Message || c.AnswerID == p.Message }); i >= 0 {
		c := calls[i]
		return c, c.Outcome == "" || c.Outcome == calllog.OutcomeAnswered, nil
	}
	i := slices.IndexFunc(calls, func(c calllog.Invocation) bool {
		return c.Member && c.Outcome == "" && c.ChannelID == p.Channel && !before(p.Message, c.MessageID) && inThread(c, p.Thread)
	})
	if i < 0 {
		return calllog.Invocation{}, false, nil
	}
	return calls[i], true, nil
}

// before reports whether the message a was posted in an earlier millisecond
// than b, as their UUIDv7 say.
func before(a, b uuid.UUID) bool { return bytes.Compare(a[:6], b[:6]) < 0 }

// inThread reports whether a message in thread (zero for the top) is
// where the question of c is answered.
func inThread(c calllog.Invocation, thread uuid.UUID) bool {
	if thread == (uuid.UUID{}) {
		return c.ThreadRootID == thread
	}
	return thread == cmp.Or(c.ThreadRootID, c.MessageID)
}

// Answer closes the open call id as answered by the message reply; false
// when it closed meanwhile.
func (s *Service) Answer(ctx context.Context, id, reply uuid.UUID) (bool, error) {
	return s.p.Store.AnswerStepCall(ctx, id, reply, s.p.Now())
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

// End closes the open call id with outcome, once nothing waits for it,
// and says whether it is a step's: a late answer of an agent that is no
// member is then refused, a member's stays a message.
func (s *Service) End(ctx context.Context, id uuid.UUID, outcome calllog.Outcome) (bool, error) {
	c, ok, err := s.Of(ctx, id)
	if err != nil || !ok || c.Outcome != "" {
		return ok, err
	}
	return true, s.p.Close(ctx, id, outcome)
}

// Lapse closes as timedOut the members' calls past the longest wait of a
// step, whose run went without ending them. Any other agent's ends with
// its read handle.
func (s *Service) Lapse(ctx context.Context) error {
	now := s.p.Now()
	_, err := s.p.Store.LapseStepCalls(ctx, now.Add(-Kept), now)
	return err
}
