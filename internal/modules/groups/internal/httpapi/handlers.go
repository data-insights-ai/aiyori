// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the groups module's operations and declares its
// personal data. Its errors are identity's, which the core's status
// mapping answers.
package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/groups"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/claims"
)

// Handlers implements api.GroupsOperations.
type Handlers struct {
	service *groups.Service
	claims  *claims.Service
}

// NewHandlers answers with service and its claims.
func NewHandlers(service *groups.Service, c *claims.Service) *Handlers {
	return &Handlers{service: service, claims: c}
}

// ListGroups implements api.GroupsOperations.
func (h *Handlers) ListGroups(ctx context.Context, _ api.ListGroupsRequestObject) (api.ListGroupsResponseObject, error) {
	all, err := h.service.Groups(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]api.Group, len(all))
	for i, g := range all {
		items[i] = toGroup(ctx, g)
	}
	return api.ListGroups200JSONResponse{Items: items}, nil
}

// CreateGroup implements api.GroupsOperations.
func (h *Handlers) CreateGroup(ctx context.Context, r api.CreateGroupRequestObject) (api.CreateGroupResponseObject, error) {
	n := groups.New{Handle: r.Body.Handle, DisplayName: r.Body.DisplayName}
	if r.Body.MemberIds != nil {
		for _, id := range *r.Body.MemberIds {
			n.Members = append(n.Members, uuid.UUID(id))
		}
	}
	g, err := h.service.Create(ctx, n)
	if err != nil {
		return nil, err
	}
	return api.CreateGroup201JSONResponse(toGroup(ctx, g)), nil
}

// GetGroup implements api.GroupsOperations.
func (h *Handlers) GetGroup(ctx context.Context, r api.GetGroupRequestObject) (api.GetGroupResponseObject, error) {
	g, err := h.service.Group(ctx, uuid.UUID(r.GroupId))
	if err != nil {
		return nil, err
	}
	return api.GetGroup200JSONResponse(toGroup(ctx, g)), nil
}

// UpdateGroup implements api.GroupsOperations.
func (h *Handlers) UpdateGroup(ctx context.Context, r api.UpdateGroupRequestObject) (api.UpdateGroupResponseObject, error) {
	g, err := h.service.Update(ctx, uuid.UUID(r.GroupId), groups.Change{Handle: r.Body.Handle, DisplayName: r.Body.DisplayName})
	if err != nil {
		return nil, err
	}
	return api.UpdateGroup200JSONResponse(toGroup(ctx, g)), nil
}

// DeleteGroup implements api.GroupsOperations.
func (h *Handlers) DeleteGroup(ctx context.Context, r api.DeleteGroupRequestObject) (api.DeleteGroupResponseObject, error) {
	if err := h.service.Delete(ctx, uuid.UUID(r.GroupId)); err != nil {
		return nil, err
	}
	return api.DeleteGroup204Response{}, nil
}

// AddGroupMember implements api.GroupsOperations.
func (h *Handlers) AddGroupMember(ctx context.Context, r api.AddGroupMemberRequestObject) (api.AddGroupMemberResponseObject, error) {
	g, err := h.service.AddMember(ctx, uuid.UUID(r.GroupId), uuid.UUID(r.UserId))
	if err != nil {
		return nil, err
	}
	return api.AddGroupMember200JSONResponse(toGroup(ctx, g)), nil
}

// RemoveGroupMember implements api.GroupsOperations.
func (h *Handlers) RemoveGroupMember(ctx context.Context, r api.RemoveGroupMemberRequestObject) (api.RemoveGroupMemberResponseObject, error) {
	g, err := h.service.RemoveMember(ctx, uuid.UUID(r.GroupId), uuid.UUID(r.UserId))
	if err != nil {
		return nil, err
	}
	return api.RemoveGroupMember200JSONResponse(toGroup(ctx, g)), nil
}

func toGroup(ctx context.Context, g groups.Group) api.Group {
	members := make([]types.UUID, len(g.Members))
	for i, id := range g.Members {
		members[i] = types.UUID(id)
	}
	out := api.Group{
		Id: types.UUID(g.ID), Handle: g.Handle, DisplayName: g.DisplayName, CreatedBy: types.UUID(g.CreatedBy),
		CreatedAt: g.CreatedAt, UpdatedAt: g.UpdatedAt, MemberIds: members,
	}
	if g.ManagedBy != nil {
		out.Managed = new(true)
		if g.ManagedByName != "" {
			out.ManagedBy = new(g.ManagedByName)
		}
	}
	if g.ClaimProvider != nil {
		out.Claim = &api.GroupClaim{ProviderId: types.UUID(*g.ClaimProvider), ProviderName: g.ManagedByName, Claim: g.Claim}
	}
	return out
}

// SetGroupClaim implements api.GroupsOperations.
func (h *Handlers) SetGroupClaim(ctx context.Context, r api.SetGroupClaimRequestObject) (api.SetGroupClaimResponseObject, error) {
	g, err := h.claims.SetClaim(ctx, uuid.UUID(r.GroupId), new(uuid.UUID(r.Body.ProviderId)), r.Body.Claim)
	if err != nil {
		return nil, err
	}
	return api.SetGroupClaim200JSONResponse(toGroup(ctx, g)), nil
}

// ClearGroupClaim implements api.GroupsOperations.
func (h *Handlers) ClearGroupClaim(ctx context.Context, r api.ClearGroupClaimRequestObject) (api.ClearGroupClaimResponseObject, error) {
	g, err := h.claims.SetClaim(ctx, uuid.UUID(r.GroupId), nil, "")
	if err != nil {
		return nil, err
	}
	return api.ClearGroupClaim200JSONResponse(toGroup(ctx, g)), nil
}
