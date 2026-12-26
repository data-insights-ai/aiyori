// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package admission decides every call of an agent as it is asked (ADR
// 0040): its depth, its grant without membership and the caps, and logs
// it in the asking message's transaction, as chat's port
// chat.Invocations (Chat).
package admission

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/calllog"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/depth"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/grants"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/handles"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/limits"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/revoke"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/rules"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/runtime"
)

// Ask is one invocation to decide: who asked which agent where, by
// what trigger, from a message of Depth (0 for a person's).
type Ask struct {
	grants.Request
	Trigger calllog.Trigger
	// AgentID counts a wake no person asked (AskerID nil) against the
	// agent rather than one key all such wakes would share.
	AskerID, AgentID, ChannelID uuid.UUID
	Depth                       int
}

// Refusal is why an invocation was refused.
type Refusal string

// The refusals: Admit's (grants.Reason), a chain of agents too deep, and
// a cap reached.
const (
	RefusedEncrypted               = Refusal(grants.ReasonEncrypted)
	RefusedNotInvocable            = Refusal(grants.ReasonNotInvocable)
	RefusedGuest                   = Refusal(grants.ReasonGuest)
	RefusedAskerNotMember          = Refusal(grants.ReasonAskerNotMember)
	RefusedOwnerNotMember          = Refusal(grants.ReasonOwnerNotMember)
	RefusedAskerNotOwner           = Refusal(grants.ReasonAskerNotOwner)
	RefusedWorkspaceOff            = Refusal(grants.ReasonWorkspaceOff)
	RefusedConversationOff         = Refusal(grants.ReasonConversationOff)
	RefusedAssistantsOff           = Refusal(grants.ReasonAssistantsOff)
	RefusedModuleOff               = Refusal(grants.ReasonModuleOff)
	RefusedUnknown                 = Refusal(grants.ReasonUnknown)
	RefusedTooDeep         Refusal = "tooDeep"
	RefusedCapped          Refusal = "capped"
)

// Outcome is how a refused invocation's reply closes: agentUnreachable
// (the AnswerProblem the asker sees) for a switched-off module, refused
// otherwise.
func (r Refusal) Outcome() calllog.Outcome {
	if grants.Reason(r).Unreachable() {
		return calllog.OutcomeAgentUnreachable
	}
	return calllog.OutcomeRefused
}

// Admission is Admit's answer: Refused, with RetryAfter for a cap, or the
// Grant and Hops of the invocation; Member when the agent is a member and
// reads as today.
type Admission struct {
	Grant      grants.Grant
	Member     bool
	Hops       int
	Refused    Refusal
	RetryAfter time.Duration
}

// Admitted reports whether the invocation may run.
func (a Admission) Admitted() bool { return a.Refused == "" }

// Store logs the calls and reads what decides them.
type Store interface {
	// LockRules takes the advisory locks of the rules l names until the
	// transaction ends (revoke.RuleLock): shared, as a call reads them.
	LockRules(ctx context.Context, l revoke.RuleLock) error
	// Rules are the workspace's switch, the channel's, its policy for
	// the agent and the yeses to it there.
	Rules(ctx context.Context, channel, agent uuid.UUID) (rules.Rules, error)
	OpenInvocation(ctx context.Context, i calllog.Invocation) error
	// OpenWithoutMembership are the agent's open invocations in channel
	// that are not a member's, oldest first.
	OpenWithoutMembership(ctx context.Context, agent, channel uuid.UUID) ([]calllog.Invocation, error)
	// OpenHops are the hops of the agent's open invocations in channel.
	OpenHops(ctx context.Context, agent, channel uuid.UUID) ([]int, error)
	// These are the workflows' steps' calls
	// (stepcalls.Store).
	StepCalls(ctx context.Context, agent uuid.UUID, since time.Time) ([]calllog.Invocation, error)
	AnswerStepCall(ctx context.Context, id, answer uuid.UUID, at time.Time) (bool, error)
	AnswerTo(ctx context.Context, agent, channel, reply uuid.UUID, since time.Time) (uuid.UUID, error)
	LockStepCalls(ctx context.Context, agent uuid.UUID) error
	// EndHandles ends the open handles in scope (revoke.Store).
	EndHandles(ctx context.Context, scope handles.Scope, reason handles.Reason, at time.Time) (int, error)
}

// People tells which accounts are people and which guests (identity).
type People interface {
	PeopleOf(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
	Guests(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
}

// Handles are the read handles of external calls (handles.Service): a
// call gets one as it opens, which reads until the time a workflow's step
// waits, zero for the usual end; chat reads by the one presented, and an
// answer ends the one of its call.
type Handles interface {
	Issue(ctx context.Context, inv calllog.Invocation, until time.Time) (string, handles.Handle, error)
	Presented(ctx context.Context) (*calllog.Invocation, error)
	CloseReply(ctx context.Context, replyID uuid.UUID, outcome calllog.Outcome) error
}

// Ports are what admission needs.
type Ports struct {
	Store  Store
	People People
	// Caps count invocations against the caps; nil limiters cap nothing.
	Caps limits.Caps
	// Describe derives an agent's runtime, owner and host
	// (runtime.Describer).
	Describe func(ctx context.Context, id uuid.UUID, kind identity.Kind) (runtime.Described, error)
	Handles  Handles
	Now      func() time.Time
}

// Service decides the calls.
type Service struct {
	p Ports
}

// New returns admission on p.
func New(p Ports) *Service { return &Service{p: p} }

// Admit decides one invocation (ADR 0040): past chat.MaxAgentDepth it is
// refused for every runtime; without membership grants.Admit decides it
// and its grant; an admitted one counts against the caps unless the agent
// is a member, which is reached as today (its hosted runs keep their own
// limits), or its trigger is a delivery to a member or an integration's
// firing. It writes nothing; a limiter that fails is an error.
func (s *Service) Admit(ctx context.Context, a Ask) (Admission, error) {
	hops, err := depth.Next(a.Depth)
	if err != nil {
		return Admission{Refused: RefusedTooDeep}, nil
	}
	d := grants.Admit(a.Request)
	if !d.Admitted() {
		return Admission{Refused: Refusal(d.Refused)}, nil
	}
	if d.Member {
		return Admission{Member: true, Hops: hops}, nil
	}
	retry, err := s.p.Caps.Allow(ctx, string(a.Trigger), a.AskerID, a.AgentID, a.ChannelID)
	switch {
	case errors.Is(err, limits.ErrCapped):
		return Admission{Refused: RefusedCapped, RetryAfter: retry}, nil
	case err != nil:
		return Admission{}, err
	}
	return Admission{Grant: d.Grant, Member: d.Member, Hops: hops}, nil
}

// MessageDepth is the depth of a message by author in channel: 0 for a
// person's, for an agent's the highest hops of its open invocations
// there and at least 1.
func (s *Service) MessageDepth(ctx context.Context, author uuid.UUID, byAgent bool, channel uuid.UUID) (int, error) {
	if !byAgent {
		return 0, nil
	}
	hops, err := s.p.Store.OpenHops(ctx, author, channel)
	return depth.OfMessage(true, hops), err
}
