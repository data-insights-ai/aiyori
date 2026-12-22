// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package handles

import (
	"errors"
	"uuid"
)

// Reason is why handles ended before they expired.
type Reason string

// The events that end handles at once (docs/explanation/agents.md, "The read handle").
const (
	ReplyClosed      Reason = "replyClosed"
	ReplyStopped     Reason = "replyStopped"
	AskerDisabled    Reason = "askerDisabled"
	AskerErased      Reason = "askerErased"
	AskerLeft        Reason = "askerLeft"
	MentionDeleted   Reason = "mentionDeleted"
	MentionEdited    Reason = "mentionEdited"
	PolicyOff        Reason = "policyOff"
	ConsentWithdrawn Reason = "consentWithdrawn"
	WorkspaceOff     Reason = "workspaceOff"
	ConversationOff  Reason = "conversationOff"
	AgentDisabled    Reason = "agentDisabled"
	AccessRevoked    Reason = "accessRevoked"
	OwnerChanged     Reason = "ownerChanged"
	OwnerLeft        Reason = "ownerLeft"
	IntegrationsOff  Reason = "integrationsOff"
	RuntimeNone      Reason = "runtimeNone"
	AskersNarrowed   Reason = "askersNarrowed"
)

// Scope is which open handles an event ends: those of invocations that
// match every id set, or Every one.
type Scope struct {
	Invocation, Message, Agent, Channel, Asker uuid.UUID
	Every                                      bool
}

// Empty reports a scope that names nothing: a store ends nothing for it,
// never everything by mistake.
func (s Scope) Empty() bool {
	return !s.Every && s == (Scope{})
}

// Event is something that ends handles, with the ids its reason needs.
type Event struct {
	Reason                                     Reason
	Invocation, Message, Agent, Channel, Asker uuid.UUID
}

// ErrEvent refuses an event of an unknown reason or without the ids its
// reason is scoped by.
var ErrEvent = errors.New("invocations: an event ending handles names no reason it knows or misses an id")

// need is what each reason's scope is made of.
type need struct{ invocation, message, agent, channel, asker, every bool }

var needs = map[Reason]need{
	ReplyClosed:      {invocation: true},
	ReplyStopped:     {invocation: true},
	MentionDeleted:   {message: true},
	MentionEdited:    {message: true},
	AskerDisabled:    {asker: true},
	AskerErased:      {asker: true},
	AskerLeft:        {asker: true, channel: true},
	PolicyOff:        {agent: true, channel: true},
	ConsentWithdrawn: {agent: true, channel: true},
	ConversationOff:  {channel: true},
	AgentDisabled:    {agent: true},
	AccessRevoked:    {agent: true},
	OwnerChanged:     {agent: true},
	RuntimeNone:      {agent: true},
	AskersNarrowed:   {agent: true},
	OwnerLeft:        {agent: true, channel: true},
	WorkspaceOff:     {every: true},
	IntegrationsOff:  {every: true},
}

// Scope is the handles e ends: an invocation's when its reply closes or
// stops; a message's invocations when the mention is deleted or edited;
// the asker's (in the conversation they lost); the agent's (in the
// conversation whose policy, yes or owner it lost); a conversation's when
// its switch turns off; every one when the workspace's switch or
// integrations turn off.
func (e Event) Scope() (Scope, error) {
	n, ok := needs[e.Reason]
	if !ok {
		return Scope{}, ErrEvent
	}
	var s Scope
	for _, part := range []struct {
		needed bool
		id     uuid.UUID
		to     *uuid.UUID
	}{
		{n.invocation, e.Invocation, &s.Invocation}, {n.message, e.Message, &s.Message}, {n.agent, e.Agent, &s.Agent},
		{n.channel, e.Channel, &s.Channel}, {n.asker, e.Asker, &s.Asker},
	} {
		if !part.needed {
			continue
		}
		if part.id == (uuid.UUID{}) {
			return Scope{}, ErrEvent
		}
		*part.to = part.id
	}
	s.Every = n.every
	return s, nil
}
