// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/revoke"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/rules"
)

// The rules' rows and values (internal/rules).
type (
	// Policy is a channel's grant for one agent, set by its owners.
	Policy = rules.Policy
	// Consent is a member's yes to an agent in a direct or group
	// conversation; one a hold keeps erased is no yes (Counts).
	Consent = rules.Consent
	// Switch turns mention without membership off in one conversation.
	Switch = rules.Switch
	// Rules are what a conversation allows an agent that is no member.
	Rules = rules.Rules
	// Conversation is what a conversation allows agents that are no
	// member there, as its people see it.
	Conversation = rules.Conversation
	// RuleLock names the advisory locks of the rules (revoke.RuleLock).
	RuleLock = revoke.RuleLock
	// LockKey is one advisory lock of a RuleLock.
	LockKey = revoke.LockKey
)

// MentionWithoutMembership says whether the workspace lets agents be
// mentioned where they are no member.
func (s *Service) MentionWithoutMembership(ctx context.Context) (bool, error) {
	return s.rules.MentionWithoutMembership(ctx)
}

// SetMentionWithoutMembership turns the workspace's switch, for an admin.
func (s *Service) SetMentionWithoutMembership(ctx context.Context, on bool) (bool, error) {
	return s.rules.SetMentionWithoutMembership(ctx, on)
}

// ConversationOf is what the conversation the caller reads allows agents
// that are no member there.
func (s *Service) ConversationOf(ctx context.Context, channel uuid.UUID) (Conversation, error) {
	return s.rules.ConversationOf(ctx, channel)
}

// ChannelGrant is the grant of the channel the caller reads for agent,
// set false without one (getAgentCapabilities).
func (s *Service) ChannelGrant(ctx context.Context, channel, agent uuid.UUID) (reach string, documents, set bool, err error) {
	c, err := s.rules.ConversationOf(ctx, channel)
	if err != nil {
		return "", false, false, err
	}
	for _, p := range c.Policies {
		if p.AgentID == agent {
			return string(p.Grant.Reach), p.Grant.Documents, true, nil
		}
	}
	return "", false, false, nil
}

// SwitchConversation turns mention without membership off in a
// conversation, or back to what the workspace says.
func (s *Service) SwitchConversation(ctx context.Context, channel uuid.UUID, off bool) (Conversation, error) {
	return s.rules.SwitchConversation(ctx, channel, off)
}

// SetPolicy sets the grant an agent that is no member reads by in a
// channel, for its owners and admins.
func (s *Service) SetPolicy(ctx context.Context, channel, agent uuid.UUID, g Grant) (Policy, error) {
	return s.rules.SetPolicy(ctx, channel, agent, g)
}

// RemovePolicy returns an agent to the default grant in a channel.
func (s *Service) RemovePolicy(ctx context.Context, channel, agent uuid.UUID) error {
	return s.rules.RemovePolicy(ctx, channel, agent)
}

// Consent is the caller's yes to an agent in a direct or group
// conversation.
func (s *Service) Consent(ctx context.Context, channel, agent uuid.UUID) (Consent, error) {
	return s.rules.Consent(ctx, channel, agent)
}

// WithdrawConsent withdraws the caller's yes to an agent there.
func (s *Service) WithdrawConsent(ctx context.Context, channel, agent uuid.UUID) error {
	return s.rules.WithdrawConsent(ctx, channel, agent)
}
