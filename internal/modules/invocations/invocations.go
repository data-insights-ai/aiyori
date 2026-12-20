// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package invocations is the invocations module
// (docs/adr/0040-agents.md): the one log of every
// call of an agent, hosted, external or none, with the grant it may read,
// the read handle of an external agent, what a conversation allows outside
// agents, the notices askers were shown and the owners' envelope opt-ins,
// and their part of a person's export and erasure. Its parts are under
// internal/ (README.md); this package is their facade, the ports, the
// errors and the events.
package invocations

import (
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/calllog"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/grants"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/runtime"
)

// ModuleName is the module's name: its schema and fragment.
const ModuleName = "invocations"

// Trigger is what made the call.
type Trigger = calllog.Trigger

// The triggers.
const (
	TriggerMention         = calllog.TriggerMention
	TriggerDirect          = calllog.TriggerDirect
	TriggerMembership      = calllog.TriggerMembership
	TriggerObserve         = calllog.TriggerObserve
	TriggerEventRule       = calllog.TriggerEventRule
	TriggerWorkflow        = calllog.TriggerWorkflow
	TriggerCommand         = calllog.TriggerCommand
	TriggerOutgoingWebhook = calllog.TriggerOutgoingWebhook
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
// (docs/explanation/documents-and-polls.md) of what it reaches when Documents is set.
type Grant = grants.Grant

// Runtime is how an agent answers (docs/explanation/agents.md, "The runtime"), derived by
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

// Agent is a service account as Agents give it: its account without
// what other modules know (Webhook, OptedIn), and its owner, Nobody for
// the organization's.
type Agent = runtime.Agent

// RuntimeOf is the account's runtime: hosted for an assistant, external
// for a person's or the organization's own service account with a webhook
// and its owner's envelope opt-in, none for every other account whatever
// keys it holds.
func RuntimeOf(a Account) Runtime { return runtime.Of(a) }

// Outcome is how an invocation ended; empty while it is open.
type Outcome = calllog.Outcome

// The outcomes.
const (
	OutcomeAnswered         = calllog.OutcomeAnswered
	OutcomeDelivered        = calllog.OutcomeDelivered
	OutcomeFailed           = calllog.OutcomeFailed
	OutcomeStopped          = calllog.OutcomeStopped
	OutcomeTimedOut         = calllog.OutcomeTimedOut
	OutcomeAgentUnreachable = calllog.OutcomeAgentUnreachable
	OutcomeRefused          = calllog.OutcomeRefused
)

// Nobody is the id an erased or expired asker leaves behind: the row stays
// for the log and its sums and names no one (ADR 0016).
var Nobody = runtime.Nobody

// Invocation is one call of an agent (calllog.Invocation).
type Invocation = calllog.Invocation
