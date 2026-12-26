// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
)

// CreateInvites implements api.StrictServerInterface. A row that fails gets
// a problem. One that is no refusal is logged beside it: failing the
// request would lose the links issued for the other rows.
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
		if items[i], err = ToInviteResult(ctx, res); err != nil {
			h.logger.LogAttrs(ctx, slog.LevelError, "create an invitation", slog.Int("row", i), slog.Any("error", err))
		}
	}
	return api.CreateInvites200JSONResponse{Items: items}, nil
}

// ToInviteResult is a row's outcome as createInvites answers it, with the
// link of an invitation that was not mailed. An error that is no refusal
// of the row's is an internal problem in it, and returned for the log.
func ToInviteResult(ctx context.Context, res invitations.InviteResult) (api.InviteResult, error) {
	out := api.InviteResult{Email: res.Email}
	if res.Err == nil {
		i := toInvite(res.Issued.Invite)
		out.Invite = &i
		if !res.Issued.Mailed {
			out.Invite.Link = &res.Issued.Link
		}
		return out, nil
	}
	status, ok := Status(res.Err)
	if !ok {
		p := api.ProblemInternal.Problem(ctx, "")
		out.Problem = &api.InviteProblem{Type: p.Type, Title: p.Title, Status: p.Status, Instance: p.Instance}
		return out, res.Err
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

// toInvite is an invitation without its link, which only its issuing
// answer carries; an invitation of an earlier release that was mailed
// went in its request, so its mail was sent.
func toInvite(i identity.Invite) api.Invite {
	out := api.Invite{Id: types.UUID(i.ID), Email: types.Email(i.Email), Role: api.Role(i.Role), ExpiresAt: i.ExpiresAt, Mailed: i.Mailed}
	switch {
	case i.MailState != "":
		out.MailState = new(api.InviteMailState(i.MailState))
	case i.Mailed:
		out.MailState = new(api.InviteMailStateSent)
	}
	return out
}

// ListInvites implements api.StrictServerInterface.
func (h *Handlers) ListInvites(ctx context.Context, _ api.ListInvitesRequestObject) (api.ListInvitesResponseObject, error) {
	list, err := h.parts.Invitations.ListInvites(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]api.Invite, len(list))
	for i, invite := range list {
		items[i] = toInvite(invite)
	}
	return api.ListInvites200JSONResponse{Items: items}, nil
}

// ResendInviteMail implements api.StrictServerInterface.
func (h *Handlers) ResendInviteMail(ctx context.Context, r api.ResendInviteMailRequestObject) (api.ResendInviteMailResponseObject, error) {
	invite, err := h.parts.Invitations.ResendMail(ctx, uuid.UUID(r.InviteId))
	if err != nil {
		return nil, err
	}
	return api.ResendInviteMail200JSONResponse(toInvite(invite)), nil
}

// SetUserRole implements api.StrictServerInterface.
func (h *Handlers) SetUserRole(ctx context.Context, r api.SetUserRoleRequestObject) (api.SetUserRoleResponseObject, error) {
	u, err := h.parts.Accounts.SetRole(ctx, uuid.UUID(r.UserId), identity.Role(r.Body.Role))
	if err != nil {
		return nil, err
	}
	out, err := h.user(ctx, u)
	if err != nil {
		return nil, err
	}
	return api.SetUserRole200JSONResponse(out), nil
}

// UpdateGuest implements api.StrictServerInterface.
func (h *Handlers) UpdateGuest(ctx context.Context, r api.UpdateGuestRequestObject) (api.UpdateGuestResponseObject, error) {
	u, err := h.parts.Guests.UpdateGuest(ctx, uuid.UUID(r.UserId), r.Body.GuestUntil)
	if err != nil {
		return nil, err
	}
	out, err := h.user(ctx, u)
	if err != nil {
		return nil, err
	}
	return api.UpdateGuest200JSONResponse(out), nil
}
