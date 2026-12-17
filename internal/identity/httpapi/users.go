// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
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
		q.Kind = identity.Kind(*r.Params.Kind)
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

// users are us as the API shows them, each agent with its runtime, which
// identity derives with the invocations module (ADR 0040).
func (h *Handlers) users(ctx context.Context, us ...identity.User) ([]api.User, error) {
	runtimes, err := h.service.RuntimesOf(ctx, us)
	if err != nil {
		return nil, err
	}
	out := make([]api.User, len(us))
	for i, u := range us {
		out[i] = toUser(u)
		if r, ok := runtimes[u.ID]; ok {
			out[i].Runtime = new(api.UserRuntime(r))
		}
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
		Id: types.UUID(u.ID), Kind: api.Kind(u.Kind), Email: email, DisplayName: u.DisplayName, Initials: optional(u.Initials),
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
