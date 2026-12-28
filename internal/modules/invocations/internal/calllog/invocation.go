// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package calllog is the invocations module's log (docs/explanation/agents.md, "The
// invocation log"): one row per call of an agent, hosted, external or
// none, never its text, and which rows an admin and an agent's owner read.
package calllog

import (
	"cmp"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/grants"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/runtime"
)

// Trigger is what made the call.
type Trigger string

// The triggers.
const (
	TriggerMention         Trigger = "mention"
	TriggerDirect          Trigger = "direct"
	TriggerMembership      Trigger = "membership"
	TriggerObserve         Trigger = "observe"
	TriggerEventRule       Trigger = "eventRule"
	TriggerWorkflow        Trigger = "workflow"
	TriggerCommand         Trigger = "command"
	TriggerOutgoingWebhook Trigger = "outgoingWebhook"
)

// Outcome is how an invocation ended; empty while it is open.
type Outcome string

// The outcomes.
const (
	OutcomeAnswered         Outcome = "answered"
	OutcomeDelivered        Outcome = "delivered"
	OutcomeFailed           Outcome = "failed"
	OutcomeStopped          Outcome = "stopped"
	OutcomeTimedOut         Outcome = "timedOut"
	OutcomeAgentUnreachable Outcome = "agentUnreachable"
	OutcomeRefused          Outcome = "refused"
)

// Invocation is one call of an agent. MessageID and ReplyID are zero when
// it has none, AnswerID unless a member's own message answered it (Answer), ThreadRootID when the message is in no thread; AskerID is
// runtime.Nobody once the asker was forgotten; Cost is nil where Aiyori
// cannot know it. Member: the agent was a member there and reads as one,
// not by the Grant.
type Invocation struct {
	ID, AgentID, AskerID, ChannelID  uuid.UUID
	MessageID, ReplyID, ThreadRootID uuid.UUID
	AnswerID                         uuid.UUID
	Member                           bool
	Trigger                          Trigger
	Hops                             int
	Grant                            grants.Grant
	Runtime                          runtime.Runtime
	Host                             string
	Outcome                          Outcome
	Cost                             *float64
	CreatedAt, ClosedAt              time.Time
}

// Answer is the message that answers the call: a member's own, else its
// reply.
func (i Invocation) Answer() uuid.UUID { return cmp.Or(i.AnswerID, i.ReplyID) }
