// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package rules is what decides whether an agent that is no member may be
// asked (docs/explanation/agents.md, "Consent"): the workspace's and the conversations'
// switches, the channels' grants per agent and the members' yeses. Each
// change that takes access away runs as a revocation (internal/revoke),
// which ends the read handles it gave and closes their calls in its
// transaction, behind the rules' locks.
package rules

import (
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/grants"
)

// Policy is a channel's grant for one agent, set by its owners.
type Policy struct {
	ChannelID, AgentID uuid.UUID
	Grant              grants.Grant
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

// Rules are what a conversation allows an agent that is no member:
// whether the workspace's switch for mention without membership is on
// (off by default), whether the conversation turned it off, the channel
// owners' grant for the agent (nil for none) and the yeses to it.
type Rules struct {
	Workspace, SwitchedOff bool
	Policy                 *grants.Grant
	// Yeses are the members' consents to the agent there, of a direct or
	// group conversation.
	Yeses []grants.Yes
}
