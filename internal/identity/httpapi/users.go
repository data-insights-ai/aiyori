// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"slices"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
	"github.com/data-insights-ai/aiyori/internal/maybe"
)

// GetMe implements api.StrictServerInterface.
func (h *Handlers) GetMe(ctx context.Context, _ api.GetMeRequestObject) (api.GetMeResponseObject, error) {
	me, err := h.service.Me(ctx)
	if err != nil {
		return nil, err
	}
	out, err := h.user(ctx, me)
	if err != nil {
		return nil, err
	}
	return api.GetMe200JSONResponse(out), nil
}

// ListUsers implements api.StrictServerInterface.
func (h *Handlers) ListUsers(ctx context.Context, r api.ListUsersRequestObject) (api.ListUsersResponseObject, error) {
	q := people.UserQuery{Text: maybe.Value(r.Params.Q), Cursor: maybe.Value(r.Params.Cursor)}
	if r.Params.Kind != nil {
		q.Kinds = storedKinds(*r.Params.Kind)
	}
	if r.Params.Role != nil {
		q.Role = identity.Role(*r.Params.Role)
	}
	if r.Params.Limit != nil {
		q.Limit = *r.Params.Limit
	}
	page, err := h.parts.People.Users(ctx, q)
	if err != nil {
		return nil, err
	}
	items, err := h.users(ctx, page.Items...)
	if err != nil {
		return nil, err
	}
	if r.Params.Kind != nil {
		// The database keeps assistant and service; which service account is
		// an agent, a workflow's or a system account is derived, so a page
		// may hold fewer than its limit and its cursor still leads on.
		items = slices.DeleteFunc(items, func(u api.User) bool { return u.Kind != *r.Params.Kind })
	}
	out := api.ListUsers200JSONResponse{Items: items}
	if page.Next != "" {
		out.NextCursor = &page.Next
	}
	return out, nil
}

// DisableUser implements api.StrictServerInterface.
func (h *Handlers) DisableUser(ctx context.Context, r api.DisableUserRequestObject) (api.DisableUserResponseObject, error) {
	u, err := h.parts.Accounts.DisableUser(ctx, uuid.UUID(r.UserId))
	if err != nil {
		return nil, err
	}
	out, err := h.user(ctx, u)
	if err != nil {
		return nil, err
	}
	return api.DisableUser200JSONResponse(out), nil
}

// EnableUser implements api.StrictServerInterface.
func (h *Handlers) EnableUser(ctx context.Context, r api.EnableUserRequestObject) (api.EnableUserResponseObject, error) {
	u, err := h.parts.Accounts.EnableUser(ctx, uuid.UUID(r.UserId))
	if err != nil {
		return nil, err
	}
	out, err := h.user(ctx, u)
	if err != nil {
		return nil, err
	}
	return api.EnableUser200JSONResponse(out), nil
}

// users are us as the API shows them: each one's kind and an agent's
// runtime, which identity derives with the invocations module (ADR 0040).
func (h *Handlers) users(ctx context.Context, us ...identity.User) ([]api.User, error) {
	described, err := h.service.Describe(ctx, us)
	if err != nil {
		return nil, err
	}
	out := make([]api.User, len(us))
	for i, u := range us {
		out[i] = toUser(u)
		d := described[u.ID]
		out[i].Kind = api.Kind(d.Party)
		out[i].Runtime, out[i].Askable, out[i].Host = agentFacts(d)
		out[i].Askers = askersOf(d)
	}
	return out, nil
}

// user is u as the API shows it (users).
func (h *Handlers) user(ctx context.Context, u identity.User) (api.User, error) {
	out, err := h.users(ctx, u)
	if err != nil {
		return api.User{}, err
	}
	return out[0], nil
}

func toUser(u identity.User) api.User {
	var email *types.Email
	if u.Email != "" {
		e := types.Email(u.Email)
		email = &e
	}
	out := api.User{
		Id: types.UUID(u.ID), Kind: api.Kind(identity.PartyOf(u.Kind)), Email: email, DisplayName: u.DisplayName, Initials: optional(u.Initials),
		OwnerId: (*types.UUID)(u.OwnerID), Role: api.Role(u.Role), CreatedAt: u.CreatedAt, Disabled: u.Disabled, GuestUntil: u.GuestUntil,
		ManagedBy: optional(u.ManagedBy), ScimConnection: toConnectionRef(u.Provisions),
	}
	if email != nil {
		out.EmailConfirmed = new(u.EmailConfirmed)
	}
	if u.TitleManaged {
		out.TitleManaged = new(true)
	}
	return out
}

func toConnectionRef(p *identity.ProviderRef) *api.ScimConnectionRef {
	if p == nil {
		return nil
	}
	return &api.ScimConnectionRef{ProviderId: types.UUID(p.ID), ProviderName: p.Name}
}

// agentFacts are what the API shows of an agent beside its kind: its
// runtime, and of an external one whether it can be asked where it is no
// member and the host its webhook sends to; all nil for any other
// account.
func agentFacts(d identity.Described) (*api.AgentRuntime, *bool, *string) {
	if !d.Agent() {
		return nil, nil, nil
	}
	runtime := new(api.AgentRuntime(d.Runtime))
	if d.Runtime != identity.RuntimeExternal {
		return runtime, nil, nil
	}
	return runtime, new(d.Askable), optional(d.Host)
}

// askersOf is who may ask an askable external agent where it is no
// member; nil for every other account.
func askersOf(d identity.Described) *api.AgentAskers {
	if !d.Agent() || d.Runtime != identity.RuntimeExternal || !d.Askable || d.Askers == "" {
		return nil
	}
	return new(api.AgentAskers(d.Askers))
}

// storedKinds are the kinds the database keeps an account of kind as
// (ADR 0040): an agent is an assistant or a service account, a
// workflow's and a system account are service accounts.
func storedKinds(kind api.Kind) []identity.Kind {
	switch kind {
	case api.KindPerson:
		return []identity.Kind{identity.KindPerson}
	case api.KindAgent:
		return []identity.Kind{identity.KindAssistant, identity.KindService}
	}
	return []identity.Kind{identity.KindService}
}
