// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts"
)

// ListDrafts implements api.DraftsOperations.
func (h *Handlers) ListDrafts(ctx context.Context, r api.ListDraftsRequestObject) (api.ListDraftsResponseObject, error) {
	if r.Params.ChannelId != nil || r.Params.ThreadRootId != nil {
		return h.draftAt(ctx, r.Params.ChannelId, r.Params.ThreadRootId)
	}
	p, err := h.service.Drafts(ctx, maybe.Value(r.Params.Cursor), maybe.Value(r.Params.Limit))
	if err != nil {
		return nil, err
	}
	items, next := module.AnswerPage(p, toDraft)
	return api.ListDrafts200JSONResponse{Items: items, NextCursor: next}, nil
}

// draftAt is the page of a place: its draft, or none.
func (h *Handlers) draftAt(ctx context.Context, channelID, threadRootID *types.UUID) (api.ListDraftsResponseObject, error) {
	if channelID == nil {
		return nil, fmt.Errorf("%w: threadRootId: only with channelId", drafts.ErrInvalidInput)
	}
	d, err := h.service.DraftAt(ctx, drafts.Place{ChannelID: uuid.UUID(*channelID), ThreadRootID: uuid.UUID(maybe.Value(threadRootID))})
	switch {
	case errors.Is(err, drafts.ErrNotFound):
		return api.ListDrafts200JSONResponse{Items: []api.Draft{}}, nil
	case err != nil:
		return nil, err
	}
	return api.ListDrafts200JSONResponse{Items: []api.Draft{toDraft(d)}}, nil
}

// SaveDraft implements api.DraftsOperations.
func (h *Handlers) SaveDraft(ctx context.Context, r api.SaveDraftRequestObject) (api.SaveDraftResponseObject, error) {
	place := drafts.Place{ChannelID: uuid.UUID(r.Body.ChannelId), ThreadRootID: uuid.UUID(maybe.Value(r.Body.ThreadRootId))}
	d, kept, err := h.service.SaveDraft(ctx, place, r.Body.Markdown)
	if err != nil {
		return nil, err
	}
	if !kept {
		return api.SaveDraft204Response{}, nil
	}
	return api.SaveDraft200JSONResponse(toDraft(d)), nil
}

// DeleteDraft implements api.DraftsOperations.
func (h *Handlers) DeleteDraft(ctx context.Context, r api.DeleteDraftRequestObject) (api.DeleteDraftResponseObject, error) {
	if err := h.service.DeleteDraft(ctx, uuid.UUID(r.DraftId)); err != nil {
		return nil, err
	}
	return api.DeleteDraft204Response{}, nil
}

func toDraft(d drafts.Draft) api.Draft {
	return api.Draft{
		Id: types.UUID(d.ID), ChannelId: types.UUID(d.ChannelID), ThreadRootId: optionalID(d.ThreadRootID),
		Markdown: optionalText(d.Markdown), Snippet: d.Snippet, UpdatedAt: d.UpdatedAt,
	}
}
