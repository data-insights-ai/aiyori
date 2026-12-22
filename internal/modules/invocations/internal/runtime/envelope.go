// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runtime

import (
	"time"
	"uuid"
)

// EnvelopeVersion is the version of the invocation envelope Aiyori sends
// (InvocationEnvelope): an owner opts in to it, and an older opt-in sends
// none, so a receiver never gets a version it did not agree to.
const EnvelopeVersion = 1

// Envelope is an owner's opt-in to the invocation envelope of a version
// for their agent: with it and a webhook a service account is external
// (Account.OptedIn). Askers is who may ask it where it is no member.
type Envelope struct {
	AgentID   uuid.UUID
	Version   int
	Askers    Askers
	OptedInBy uuid.UUID
	OptedInAt time.Time
}

// Askers is who may ask an external agent where it is no member, its
// owner's choice (docs/explanation/agents.md, "Mention without
// membership"). Nobody is no opt-in at all: the agent is not asked there.
type Askers string

// The choices: a person's agent is asked by its owner alone or by every
// member of a conversation its owner is in; the organization's by
// everyone (an admin's opt-in).
const (
	AskersNobody   Askers = "nobody"
	AskersOwner    Askers = "owner"
	AskersMembers  Askers = "members"
	AskersEveryone Askers = "everyone"
)

// AskersKept is what an opt-in without a choice keeps: one the release
// before this choice wrote, which any member of the owner's conversations
// could ask (the column's default).
const AskersKept = AskersMembers

// For is the choice of the opt-in e as it holds for an agent of owner:
// everyone for the organization's (Nobody), whatever its row keeps; for a
// person's, members only when the row says so and otherwise owner, so a
// value this release does not know lets no one else ask.
func (e Envelope) For(owner uuid.UUID) Askers {
	switch {
	case owner == Nobody:
		return AskersEveryone
	case e.Askers == AskersMembers:
		return AskersMembers
	default:
		return AskersOwner
	}
}
