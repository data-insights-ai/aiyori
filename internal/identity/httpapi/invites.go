// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"errors"
	"net/http"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
)

// CreateInvites implements api.StrictServerInterface. A row that fails for
// a reason of its own (a malformed address, a role it may not have) gets
// a problem; any other failure fails the request.
func (h *Handlers) CreateInvites(ctx context.Context, r api.CreateInvitesRequestObject) (api.CreateInvitesResponseObject, error) {
	rows := make([]invitations.InviteRequest, len(r.Body.Items))
	for i, item := range r.Body.Items {
		rows[i] = invitations.InviteRequest{Email: item.Email, Role: identity.Role(item.Role),
			Guest: invitations.GuestTerms{Until: item.GuestUntil}, Mail: item.Mail != nil && *item.Mail}
		if item.ChannelIds != nil {
			rows[i].Guest.ChannelIDs = uuids(*item.ChannelIds)
		}
	}
	results, err := h.parts.Invitations.Invites(ctx, rows)
	if err != nil {
		return nil, err
	}
	items := make([]api.InviteResult, len(results))
	for i, res := range results {
		if items[i], err = toInviteResult(ctx, res); err != nil {
			return nil, err
		}
	}
	return api.CreateInvites200JSONResponse{Items: items}, nil
}

func toInviteResult(ctx context.Context, res invitations.InviteResult) (api.InviteResult, error) {
	out := api.InviteResult{Email: res.Email}
	if res.Err == nil {
		i := res.Issued.Invite
		out.Invite = &api.Invite{
			Id: types.UUID(i.ID), Email: types.Email(i.Email), Role: api.Role(i.Role), ExpiresAt: i.ExpiresAt, Mailed: res.Issued.Mailed,
		}
		if !res.Issued.Mailed {
			out.Invite.Link = &res.Issued.Link
		}
		return out, nil
	}
	status, ok := Status(res.Err)
	if !ok {
		return api.InviteResult{}, res.Err
	}
	kind, detail := api.StatusProblem(status), ""
	switch {
	case errors.Is(res.Err, identity.ErrSignInAgain):
		kind, detail = api.ProblemSignInAgain, res.Err.Error()
	case status == http.StatusUnprocessableEntity:
		detail = res.Err.Error() // names the field, as the problem writer does
	}
	p := kind.Problem(ctx, detail)
	problem := api.InviteProblem{Type: p.Type, Title: p.Title, Status: p.Status, Detail: p.Detail, Instance: p.Instance}
	if reason, ok := invitations.ReasonOf(res.Err); ok {
		problem.Reason = new(api.InviteProblemReason(reason))
	}
	out.Problem = &problem
	return out, nil
}

// SetUserRole implements api.StrictServerInterface.
func (h *Handlers) SetUserRole(ctx context.Context, r api.SetUserRoleRequestObject) (api.SetUserRoleResponseObject, error) {
	u, err := h.parts.Accounts.SetRole(ctx, uuid.UUID(r.UserId), identity.Role(r.Body.Role))
	if err != nil {
		return nil, err
	}
	return api.SetUserRole200JSONResponse(toUser(u)), nil
}

// UpdateGuest implements api.StrictServerInterface.
func (h *Handlers) UpdateGuest(ctx context.Context, r api.UpdateGuestRequestObject) (api.UpdateGuestResponseObject, error) {
	u, err := h.parts.Guests.UpdateGuest(ctx, uuid.UUID(r.UserId), r.Body.GuestUntil)
	if err != nil {
		return nil, err
	}
	return api.UpdateGuest200JSONResponse(toUser(u)), nil
}
