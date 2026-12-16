// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package invocations is the invocations module
// (docs/adr/0040-one-participant-model-for-agents.md): the one log of every
// call of an agent, hosted, external or none, with the grant it may read,
// the read handle of an external agent, what a conversation allows outside
// agents, the notices askers were shown and the owners' envelope opt-ins,
// and their part of a person's export and erasure.
package invocations

import (
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/grants"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/handles"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/runtime"
)

// ModuleName is the module's name: its schema and fragment.
const ModuleName = "invocations"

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

// Reach is how much of the conversation a grant reads.
type Reach = grants.Reach

// The reaches, from the least.
const (
	ReachIDs          = grants.IDs
	ReachMessage      = grants.Message
	ReachThread       = grants.Thread
	ReachConversation = grants.Conversation
)

// Grant is what one invocation may read: its reach, and the documents
// (ADR 0038) of what it reaches when Documents is set.
type Grant = grants.Grant

// Runtime is how an agent answers (ADR 0040, "The runtime"), derived by
// RuntimeOf.
type Runtime = runtime.Runtime

// The runtimes.
const (
	RuntimeHosted   = runtime.Hosted
	RuntimeExternal = runtime.External
	RuntimeNone     = runtime.None
)

// Account is what an agent's runtime is derived from.
type Account = runtime.Account

// RuntimeOf is the account's runtime: hosted for an assistant, external
// for a person's or the organization's own service account with a webhook
// and its owner's envelope opt-in, none for every other account whatever
// keys it holds.
func RuntimeOf(a Account) Runtime { return runtime.Of(a) }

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

// Nobody is the id an erased or expired asker leaves behind: the row stays
// for the log and its sums and names no one (ADR 0016).
var Nobody = uuid.UUID{}

// Invocation is one call of an agent. MessageID and ReplyID are zero when
// it has none, ThreadRootID when the message is in no thread; Cost is nil
// where Aiyori cannot know it. Member: the agent was a member there and
// reads as one, not by the Grant.
type Invocation struct {
	ID, AgentID, AskerID, ChannelID  uuid.UUID
	MessageID, ReplyID, ThreadRootID uuid.UUID
	Member                           bool
	Trigger                          Trigger
	Hops                             int
	Grant                            Grant
	Runtime                          Runtime
	Host                             string
	Outcome                          Outcome
	Cost                             *float64
	CreatedAt, ClosedAt              time.Time
}

// Handle is the read handle of an external invocation, by its token's
// hash; EndReason says why it ended before ExpiresAt.
type Handle = handles.Handle

// Policy is a channel's grant for one agent, set by its owners.
type Policy struct {
	ChannelID, AgentID uuid.UUID
	Grant              Grant
	SetBy              uuid.UUID
	SetAt              time.Time
}

// Consent is a member's yes to an agent in a direct or group
// conversation. ErasedAt is set on one a legal hold keeps after its
// member's erasure: it is no yes any more.
type Consent struct {
	ChannelID, AgentID, MemberID uuid.UUID
	SaidAt, ErasedAt             time.Time
}

// Counts reports whether the consent is a yes.
func (c Consent) Counts() bool { return c.ErasedAt.IsZero() }

// Switch turns mention without membership off in one conversation.
type Switch struct {
	ChannelID, OffBy uuid.UUID
	OffAt            time.Time
}

// Notice is the host a person was last told an external agent sends to.
type Notice struct {
	PersonID, AgentID uuid.UUID
	Host              string
	ShownAt           time.Time
}

// Envelope is an owner's opt-in to the invocation envelope of a version
// for their agent.
type Envelope struct {
	AgentID   uuid.UUID
	Version   int
	OptedInBy uuid.UUID
	OptedInAt time.Time
}
