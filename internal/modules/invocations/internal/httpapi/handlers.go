// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the invocations module's operations of
// api/openapi.yaml (tag "agent") by calling its service.
package httpapi

import (
	"context"
	"errors"
	"net/http"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/httpapi/agents"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/personal"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/roster"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// Handlers implement api.InvocationsOperations on the service and the
// list of every agent.
type Handlers struct {
	s      *invocations.Service
	agents *roster.Service
	one    *agents.Service
	// runtimes tell a hosted agent the caller manages from no agent, for
	// the operations only an external one has; nil: none is.
	runtimes identity.RuntimeTeller
}

// NewHandlers returns the handlers on s, the list of every agent and the
// agent as one thing; runtimes answer whether an id is a hosted agent.
func NewHandlers(s *invocations.Service, list *roster.Service, one *agents.Service, runtimes identity.RuntimeTeller) *Handlers {
	return &Handlers{s: s, agents: list, one: one, runtimes: runtimes}
}

// external is err of an operation only an external agent has (ADR 0040):
// a hosted agent the caller manages is identity.ErrWrongRuntime instead
// of not found; anyone else's and any other error stay as they are.
func (h *Handlers) external(ctx context.Context, agentID types.UUID, err error) error {
	return identity.OrWrongRuntime(ctx, h.runtimes, uuid.UUID(agentID), identity.RuntimeExternal, err, invocations.ErrNotFound)
}

// ListAgents implements api.InvocationsOperations.
func (h *Handlers) ListAgents(ctx context.Context, r api.ListAgentsRequestObject) (api.ListAgentsResponseObject, error) {
	page, next, err := h.agents.List(ctx, maybe.Value(r.Params.Cursor), paging.Limit(maybe.Value(r.Params.Limit)))
	if err != nil {
		return nil, err
	}
	out := api.ListAgents200JSONResponse{Items: make([]api.Agent, len(page))}
	for i, a := range page {
		out.Items[i] = toAgent(a)
	}
	if next != "" {
		out.NextCursor = &next
	}
	return out, nil
}

func toAgent(a roster.Agent) api.Agent {
	out := api.Agent{
		Id: types.UUID(a.ID), DisplayName: a.DisplayName, Disabled: a.Disabled,
		Runtime: api.AgentRuntime(a.Runtime), Addressing: make([]api.AgentAddressing, len(a.Addressing)), LogVisible: a.LogVisible,
	}
	if a.Runtime == identity.RuntimeExternal {
		out.Askable = new(a.Askable)
	}
	if a.Host != "" {
		out.Host = &a.Host
	}
	if a.Hosted != nil {
		out.Hosted = a.Hosted.Settings
	}
	for i, way := range a.Addressing {
		out.Addressing[i] = api.AgentAddressing(way)
	}
	if a.Initials != "" {
		out.Initials = &a.Initials
	}
	if a.Owner != invocations.Nobody {
		out.OwnerId = new(types.UUID(a.Owner))
	}
	if a.Grant != nil {
		out.Grant = new(api.InvocationGrant(a.Grant.Reach))
	}
	return out
}

var _ api.InvocationsOperations = (*Handlers)(nil)

// Status maps the module's errors to an HTTP status; false for any other
// (chat's and identity's are their adapters' to map).
func Status(err error) (int, bool) {
	switch {
	case errors.Is(err, invocations.ErrNotFound):
		return http.StatusNotFound, true
	case errors.Is(err, invocations.ErrInvalidInput):
		return http.StatusUnprocessableEntity, true
	case errors.Is(err, invocations.ErrConflict):
		return http.StatusConflict, true
	}
	return 0, false
}

// Detail reports whether err's text may go to the client: it names a
// field or the state that clashed, never a stored value.
func Detail(err error) bool {
	return errors.Is(err, invocations.ErrInvalidInput) || errors.Is(err, invocations.ErrConflict) || errors.Is(err, invocations.ErrForbidden)
}

// GetAgentSettings implements api.InvocationsOperations.
func (h *Handlers) GetAgentSettings(ctx context.Context, _ api.GetAgentSettingsRequestObject) (api.GetAgentSettingsResponseObject, error) {
	on, err := h.s.MentionWithoutMembership(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetAgentSettings200JSONResponse(h.settings(on)), nil
}

// settings are the switch with the caps.
func (h *Handlers) settings(on bool) api.AgentWorkspaceSettings {
	caps := h.s.CapSizes()
	return api.AgentWorkspaceSettings{
		MentionWithoutMembership:     on,
		InvocationsPerAskerPerHour:   caps.PerAsker,
		InvocationsPerChannelPerHour: caps.PerChannel,
	}
}

// UpdateAgentSettings implements api.InvocationsOperations.
func (h *Handlers) UpdateAgentSettings(ctx context.Context, r api.UpdateAgentSettingsRequestObject) (api.UpdateAgentSettingsResponseObject, error) {
	on, err := h.s.SetMentionWithoutMembership(ctx, r.Body.MentionWithoutMembership)
	if err != nil {
		return nil, err
	}
	return api.UpdateAgentSettings200JSONResponse(h.settings(on)), nil
}

// ListAgentInvocations implements api.InvocationsOperations.
func (h *Handlers) ListAgentInvocations(ctx context.Context, r api.ListAgentInvocationsRequestObject) (api.ListAgentInvocationsResponseObject, error) {
	after, err := paging.Cursor(r.Params.Cursor, invocations.ErrInvalidInput)
	if err != nil {
		return nil, err
	}
	p, err := h.s.AdminLog(ctx, uuid.UUID(maybe.Value(r.Params.AgentId)), uuid.UUID(maybe.Value(r.Params.ChannelId)), after, maybe.Value(r.Params.Limit))
	if err != nil {
		return nil, err
	}
	return api.ListAgentInvocations200JSONResponse(list(p)), nil
}

// ListMyAgentInvocations implements api.InvocationsOperations.
func (h *Handlers) ListMyAgentInvocations(ctx context.Context, r api.ListMyAgentInvocationsRequestObject) (api.ListMyAgentInvocationsResponseObject, error) {
	after, err := paging.Cursor(r.Params.Cursor, invocations.ErrInvalidInput)
	if err != nil {
		return nil, err
	}
	p, err := h.s.OwnerLog(ctx, uuid.UUID(r.AgentId), after, maybe.Value(r.Params.Limit))
	if err != nil {
		return nil, err
	}
	return api.ListMyAgentInvocations200JSONResponse(list(p)), nil
}

func list(p invocations.LogPage) api.AgentInvocationList {
	out := api.AgentInvocationList{Items: mapped(p.Items, personal.Invocation)}
	if p.Next != (uuid.UUID{}) {
		out.NextCursor = new(p.Next.String())
	}
	return out
}

// GetAgentNotice implements api.InvocationsOperations.
func (h *Handlers) GetAgentNotice(ctx context.Context, r api.GetAgentNoticeRequestObject) (api.GetAgentNoticeResponseObject, error) {
	n, err := h.s.NoticeFor(ctx, uuid.UUID(r.AgentId))
	if err != nil {
		return nil, err
	}
	return api.GetAgentNotice200JSONResponse(notice(n)), nil
}

// AcknowledgeAgentNotice implements api.InvocationsOperations.
func (h *Handlers) AcknowledgeAgentNotice(ctx context.Context, r api.AcknowledgeAgentNoticeRequestObject) (api.AcknowledgeAgentNoticeResponseObject, error) {
	n, err := h.s.NoticeShown(ctx, uuid.UUID(r.AgentId), r.Body.Host)
	if err != nil {
		return nil, err
	}
	return api.AcknowledgeAgentNotice200JSONResponse(notice(n)), nil
}

func notice(n invocations.NoticeState) api.AgentNotice {
	out := api.AgentNotice{AgentId: types.UUID(n.AgentID), Host: n.Host, Due: n.Due}
	if n.Shown != "" {
		out.ShownHost = &n.Shown
	}
	return out
}

// GetAgentEnvelope implements api.InvocationsOperations.
func (h *Handlers) GetAgentEnvelope(ctx context.Context, r api.GetAgentEnvelopeRequestObject) (api.GetAgentEnvelopeResponseObject, error) {
	e, ok, err := h.s.EnvelopeFor(ctx, uuid.UUID(r.AgentId))
	switch {
	case err != nil:
		return nil, h.external(ctx, r.AgentId, err)
	case !ok:
		return nil, h.external(ctx, r.AgentId, invocations.ErrNotFound)
	}
	return api.GetAgentEnvelope200JSONResponse(envelope(e)), nil
}

// OptInToAgentEnvelope implements api.InvocationsOperations.
func (h *Handlers) OptInToAgentEnvelope(ctx context.Context, r api.OptInToAgentEnvelopeRequestObject) (api.OptInToAgentEnvelopeResponseObject, error) {
	var askers invocations.Askers
	if r.Body.Askers != nil {
		askers = invocations.Askers(*r.Body.Askers)
	}
	e, err := h.s.OptIn(ctx, uuid.UUID(r.AgentId), r.Body.Version, askers)
	if err != nil {
		return nil, h.external(ctx, r.AgentId, err)
	}
	return api.OptInToAgentEnvelope200JSONResponse(envelope(e)), nil
}

// OptOutOfAgentEnvelope implements api.InvocationsOperations.
func (h *Handlers) OptOutOfAgentEnvelope(ctx context.Context, r api.OptOutOfAgentEnvelopeRequestObject) (api.OptOutOfAgentEnvelopeResponseObject, error) {
	if err := h.s.OptOut(ctx, uuid.UUID(r.AgentId)); err != nil {
		return nil, h.external(ctx, r.AgentId, err)
	}
	return api.OptOutOfAgentEnvelope204Response{}, nil
}

func envelope(e invocations.Envelope) api.AgentEnvelope {
	return api.AgentEnvelope{AgentId: types.UUID(e.AgentID), Version: e.Version, Askers: api.AgentAskers(e.Askers), OptedInAt: e.OptedInAt}
}

// GetChannelAgentAccess implements api.InvocationsOperations.
func (h *Handlers) GetChannelAgentAccess(ctx context.Context, r api.GetChannelAgentAccessRequestObject) (api.GetChannelAgentAccessResponseObject, error) {
	c, err := h.s.ConversationOf(ctx, uuid.UUID(r.ChannelId))
	if err != nil {
		return nil, err
	}
	return api.GetChannelAgentAccess200JSONResponse(access(c)), nil
}

// UpdateChannelAgentSwitch implements api.InvocationsOperations.
func (h *Handlers) UpdateChannelAgentSwitch(
	ctx context.Context, r api.UpdateChannelAgentSwitchRequestObject,
) (api.UpdateChannelAgentSwitchResponseObject, error) {
	c, err := h.s.SwitchConversation(ctx, uuid.UUID(r.ChannelId), r.Body.Off)
	if err != nil {
		return nil, err
	}
	return api.UpdateChannelAgentSwitch200JSONResponse(access(c)), nil
}

func access(c invocations.Conversation) api.ChannelAgentAccess {
	return api.ChannelAgentAccess{
		MentionWithoutMembership: c.Workspace, SwitchedOff: c.SwitchedOff,
		Policies: mapped(c.Policies, policy), Consents: mapped(c.Consents, consent),
	}
}

// SetChannelAgentPolicy implements api.InvocationsOperations.
func (h *Handlers) SetChannelAgentPolicy(ctx context.Context, r api.SetChannelAgentPolicyRequestObject) (api.SetChannelAgentPolicyResponseObject, error) {
	g := invocations.Grant{Reach: invocations.Reach(r.Body.Grant), Documents: maybe.Value(r.Body.Documents)}
	p, err := h.s.SetPolicy(ctx, uuid.UUID(r.ChannelId), uuid.UUID(r.AgentId), g)
	if err != nil {
		return nil, err
	}
	return api.SetChannelAgentPolicy200JSONResponse(policy(p)), nil
}

// DeleteChannelAgentPolicy implements api.InvocationsOperations.
func (h *Handlers) DeleteChannelAgentPolicy(
	ctx context.Context, r api.DeleteChannelAgentPolicyRequestObject,
) (api.DeleteChannelAgentPolicyResponseObject, error) {
	if err := h.s.RemovePolicy(ctx, uuid.UUID(r.ChannelId), uuid.UUID(r.AgentId)); err != nil {
		return nil, err
	}
	return api.DeleteChannelAgentPolicy204Response{}, nil
}

func policy(p invocations.Policy) api.AgentPolicy {
	return api.AgentPolicy{AgentId: types.UUID(p.AgentID), Grant: api.InvocationGrant(p.Grant.Reach), Documents: p.Grant.Documents, SetAt: p.SetAt}
}

// GiveAgentConsent implements api.InvocationsOperations.
func (h *Handlers) GiveAgentConsent(ctx context.Context, r api.GiveAgentConsentRequestObject) (api.GiveAgentConsentResponseObject, error) {
	c, err := h.s.Consent(ctx, uuid.UUID(r.ChannelId), uuid.UUID(r.AgentId))
	if err != nil {
		return nil, err
	}
	return api.GiveAgentConsent200JSONResponse(consent(c)), nil
}

// WithdrawAgentConsent implements api.InvocationsOperations.
func (h *Handlers) WithdrawAgentConsent(ctx context.Context, r api.WithdrawAgentConsentRequestObject) (api.WithdrawAgentConsentResponseObject, error) {
	if err := h.s.WithdrawConsent(ctx, uuid.UUID(r.ChannelId), uuid.UUID(r.AgentId)); err != nil {
		return nil, err
	}
	return api.WithdrawAgentConsent204Response{}, nil
}

func consent(c invocations.Consent) api.AgentConsent {
	return api.AgentConsent{AgentId: types.UUID(c.AgentID), MemberId: types.UUID(c.MemberID), SaidAt: c.SaidAt}
}

// mapped is each of all as to makes it, never nil: a list answers [].
func mapped[T, V any](all []T, to func(T) V) []V {
	out := make([]V, len(all))
	for i, v := range all {
		out[i] = to(v)
	}
	return out
}
