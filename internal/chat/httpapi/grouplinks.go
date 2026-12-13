// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat/grouplinks"
)

// ListChannelGroups implements api.StrictServerInterface.
func (h *Handlers) ListChannelGroups(ctx context.Context, r api.ListChannelGroupsRequestObject) (api.ListChannelGroupsResponseObject, error) {
	links, err := h.parts.GroupLinks.Links(ctx, uuid.UUID(r.ChannelId))
	if err != nil {
		return nil, err
	}
	items := make([]api.ChannelGroup, len(links))
	for i, l := range links {
		items[i] = toChannelGroup(l)
	}
	return api.ListChannelGroups200JSONResponse{Items: items}, nil
}

// LinkChannelGroup implements api.StrictServerInterface.
func (h *Handlers) LinkChannelGroup(ctx context.Context, r api.LinkChannelGroupRequestObject) (api.LinkChannelGroupResponseObject, error) {
	isDefault := r.Body != nil && r.Body.Default != nil && *r.Body.Default
	l, err := h.parts.GroupLinks.Link(ctx, uuid.UUID(r.ChannelId), uuid.UUID(r.GroupId), isDefault)
	if err != nil {
		return nil, err
	}
	return api.LinkChannelGroup200JSONResponse(toChannelGroup(l)), nil
}

// UnlinkChannelGroup implements api.StrictServerInterface.
func (h *Handlers) UnlinkChannelGroup(ctx context.Context, r api.UnlinkChannelGroupRequestObject) (api.UnlinkChannelGroupResponseObject, error) {
	if err := h.parts.GroupLinks.Unlink(ctx, uuid.UUID(r.ChannelId), uuid.UUID(r.GroupId)); err != nil {
		return nil, err
	}
	return api.UnlinkChannelGroup204Response{}, nil
}

func toChannelGroup(l grouplinks.Named) api.ChannelGroup {
	return api.ChannelGroup{GroupId: types.UUID(l.GroupID), Name: l.Name, Default: l.Default, LinkedBy: types.UUID(l.LinkedBy), LinkedAt: l.LinkedAt}
}
