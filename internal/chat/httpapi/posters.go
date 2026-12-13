// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
)

// ListChannelPosters implements api.StrictServerInterface.
func (h *Handlers) ListChannelPosters(ctx context.Context, r api.ListChannelPostersRequestObject) (api.ListChannelPostersResponseObject, error) {
	posters, err := h.service.Posters(ctx, uuid.UUID(r.ChannelId))
	if err != nil {
		return nil, err
	}
	return api.ListChannelPosters200JSONResponse(toPosterList(posters)), nil
}

// SetChannelPosters implements api.StrictServerInterface.
func (h *Handlers) SetChannelPosters(ctx context.Context, r api.SetChannelPostersRequestObject) (api.SetChannelPostersResponseObject, error) {
	in := make([]chat.Poster, len(r.Body.Items))
	for i, p := range r.Body.Items {
		in[i] = chat.Poster{Kind: chat.PosterKind(p.Kind), ID: uuid.UUID(p.Id)}
	}
	posters, err := h.parts.Channels.SetPosters(ctx, uuid.UUID(r.ChannelId), in)
	if err != nil {
		return nil, err
	}
	return api.SetChannelPosters200JSONResponse(toPosterList(posters)), nil
}

func toPosterList(posters []chat.Poster) api.ChannelPosterList {
	out := api.ChannelPosterList{Items: make([]api.ChannelPoster, len(posters))}
	for i, p := range posters {
		out.Items[i] = api.ChannelPoster{Kind: api.ChannelPosterKind(p.Kind), Id: types.UUID(p.ID)}
	}
	return out
}
