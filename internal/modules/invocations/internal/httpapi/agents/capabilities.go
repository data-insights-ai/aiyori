// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package agents

import (
	"context"
	"errors"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/roster"
)

// Capabilities is what an agent can do when the caller asks it
// (getAgentCapabilities): a hosted agent's run as getAssistantCapabilities
// described it; an external agent's grant where it is no member, with
// channel the channel's, and what its live keys let it post, for whoever
// manages its keys. channel is the nil id for none.
func (s *Service) Capabilities(ctx context.Context, id, channel uuid.UUID) (api.AgentCapabilities, error) {
	p, a, err := s.seen(ctx, id, false)
	if err != nil {
		return api.AgentCapabilities{}, err
	}
	if a.Runtime == identity.RuntimeHosted {
		ctx, err := as(ctx, p, identity.ScopeAssistantRead)
		if err != nil {
			return api.AgentCapabilities{}, err
		}
		v, err := s.p.Hosted.HostedCapabilities(ctx, id, channel)
		if err != nil {
			return api.AgentCapabilities{}, err
		}
		return api.AgentCapabilities{Runtime: api.AgentRuntimeHosted, Hosted: &v}, nil
	}
	out := api.ExternalAgentCapabilities{Askable: a.Askable}
	if a.Host != "" {
		out.Host = &a.Host
	}
	if err := s.grant(ctx, p, a, channel, &out); err != nil {
		return api.AgentCapabilities{}, err
	}
	if out.Posts, err = s.posts(ctx, p, a); err != nil {
		return api.AgentCapabilities{}, err
	}
	return api.AgentCapabilities{Runtime: api.AgentRuntimeExternal, External: &out}, nil
}

// grant is what a call of a where it is no member reads: its default,
// or the grant of channel, which the caller reads with agent:read (the
// channel's agent policy); none where a is not askable, and none for
// channel to a key without agent:read.
func (s *Service) grant(ctx context.Context, p identity.Principal, a roster.Agent, channel uuid.UUID, out *api.ExternalAgentCapabilities) error {
	if a.Grant == nil {
		return nil
	}
	out.Grant, out.Documents = new(api.InvocationGrant(a.Grant.Reach)), new(a.Grant.Documents)
	if channel == (uuid.UUID{}) || s.p.Grants == nil {
		return nil
	}
	ctx, err := as(ctx, p, identity.ScopeAgentRead)
	if err != nil {
		out.Grant, out.Documents = nil, nil
		return nil //nolint:nilerr // a key that may not read the channel's policy is told no grant
	}
	reach, documents, set, err := s.p.Grants.ChannelGrant(ctx, channel, a.ID)
	if err != nil || !set {
		return err
	}
	out.Grant, out.Documents = new(api.InvocationGrant(reach)), new(documents)
	return nil
}

// posts are what a's live keys let it post, as the key operations show
// them: only to whoever manages its keys (an admin, its owner, in a
// browser session); nil, unsaid, for anyone else.
func (s *Service) posts(ctx context.Context, p identity.Principal, a roster.Agent) (*[]api.ExternalAgentCapabilitiesPosts, error) {
	ctx, err := as(ctx, p, identity.ScopeIdentityRead)
	if err != nil || s.p.Accounts == nil {
		return nil, nil //nolint:nilerr // a key that may not read its keys is told nothing of them
	}
	keys, err := s.p.Accounts.ServiceAccountKeys(ctx, a.ID)
	if errors.Is(err, identity.ErrForbidden) || errors.Is(err, identity.ErrUnauthenticated) || errors.Is(err, identity.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	scoped := func(scope string) bool {
		return slices.ContainsFunc(keys, func(k identity.APIKey) bool { return slices.Contains(k.Scopes, scope) })
	}
	out := []api.ExternalAgentCapabilitiesPosts{}
	if scoped(identity.ScopeChatWrite) {
		out = append(out, api.ExternalAgentCapabilitiesPostsMessage, api.ExternalAgentCapabilitiesPostsReaction)
	}
	if a.Owner != (uuid.UUID{}) && scoped(identity.ScopeScheduleWrite) {
		out = append(out, api.ExternalAgentCapabilitiesPostsProposal)
	}
	return &out, nil
}
