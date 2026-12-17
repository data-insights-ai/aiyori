// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/depth"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/grants"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/limits"
)

// Kind is a conversation's kind as Admit tells them apart.
type Kind = grants.Kind

// Conversation kinds as Admit tells them apart.
const (
	KindChannel = grants.Channel
	KindDirect  = grants.Direct
	KindGroup   = grants.Group
)

// Request is what decides an invocation's admission and grant: the
// agent's runtime and owner, the conversation, the asker, the switches,
// the channel's policy or the members' yeses, and what the asker, the
// owner and a guest read (grants.Request).
type Request = grants.Request

// Yes is a member's consent as Request counts it.
type Yes = grants.Yes

// YesOf is the consent as Request counts it: one marked erased is no yes.
func YesOf(c Consent) Yes { return Yes{Member: c.MemberID, Erased: !c.Counts()} }

// Caps are the core's keyed limiters of the invocation caps
// (AGENT_INVOCATIONS_PER_ASKER_PER_HOUR, AGENT_INVOCATIONS_PER_CHANNEL_PER_HOUR).
type Caps = limits.Caps

// CapSizes are the caps per hour as configured.
type CapSizes = limits.Sizes

// Ask is one invocation to decide: who asked which agent where, by
// what trigger, from a message of Depth (0 for a person's).
type Ask struct {
	Request
	Trigger Trigger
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
func (r Refusal) Outcome() Outcome {
	if grants.Reason(r).Unreachable() {
		return OutcomeAgentUnreachable
	}
	return OutcomeRefused
}

// Admission is Admit's answer: Refused, with RetryAfter for a cap, or the
// Grant and Hops of the invocation; Member when the agent is a member and
// reads as today.
type Admission struct {
	Grant      Grant
	Member     bool
	Hops       int
	Refused    Refusal
	RetryAfter time.Duration
}

// Admitted reports whether the invocation may run.
func (a Admission) Admitted() bool { return a.Refused == "" }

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
