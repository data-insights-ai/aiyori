// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat/labels"
)

// ListLabels implements api.StrictServerInterface.
func (h *Handlers) ListLabels(ctx context.Context, _ api.ListLabelsRequestObject) (api.ListLabelsResponseObject, error) {
	ls, err := h.parts.Labels.Labels(ctx)
	if err != nil {
		return nil, err
	}
	return api.ListLabels200JSONResponse(toLabelList(ls)), nil
}

// GetLabel implements api.StrictServerInterface.
func (h *Handlers) GetLabel(ctx context.Context, r api.GetLabelRequestObject) (api.GetLabelResponseObject, error) {
	l, err := h.parts.Labels.Label(ctx, uuid.UUID(r.LabelId))
	if err != nil {
		return nil, err
	}
	return api.GetLabel200JSONResponse(toLabel(l)), nil
}

// CreateLabel implements api.StrictServerInterface.
func (h *Handlers) CreateLabel(ctx context.Context, r api.CreateLabelRequestObject) (api.CreateLabelResponseObject, error) {
	var name string
	if r.Body != nil {
		name = r.Body.Name
	}
	l, err := h.parts.Labels.Create(ctx, name)
	if err != nil {
		return nil, err
	}
	return api.CreateLabel201JSONResponse(toLabel(l)), nil
}

// UpdateLabel implements api.StrictServerInterface.
func (h *Handlers) UpdateLabel(ctx context.Context, r api.UpdateLabelRequestObject) (api.UpdateLabelResponseObject, error) {
	var name string
	if r.Body != nil {
		name = r.Body.Name
	}
	l, err := h.parts.Labels.Rename(ctx, uuid.UUID(r.LabelId), name)
	if err != nil {
		return nil, err
	}
	return api.UpdateLabel200JSONResponse(toLabel(l)), nil
}

// DeleteLabel implements api.StrictServerInterface.
func (h *Handlers) DeleteLabel(ctx context.Context, r api.DeleteLabelRequestObject) (api.DeleteLabelResponseObject, error) {
	if err := h.parts.Labels.Delete(ctx, uuid.UUID(r.LabelId)); err != nil {
		return nil, err
	}
	return api.DeleteLabel204Response{}, nil
}

// ListChannelLabels implements api.StrictServerInterface.
func (h *Handlers) ListChannelLabels(ctx context.Context, r api.ListChannelLabelsRequestObject) (api.ListChannelLabelsResponseObject, error) {
	ls, err := h.parts.Labels.OfChannel(ctx, uuid.UUID(r.ChannelId))
	if err != nil {
		return nil, err
	}
	return api.ListChannelLabels200JSONResponse(toLabelList(ls)), nil
}

// AddChannelLabel implements api.StrictServerInterface.
func (h *Handlers) AddChannelLabel(ctx context.Context, r api.AddChannelLabelRequestObject) (api.AddChannelLabelResponseObject, error) {
	if err := h.parts.Labels.Add(ctx, uuid.UUID(r.ChannelId), uuid.UUID(r.LabelId)); err != nil {
		return nil, err
	}
	return api.AddChannelLabel204Response{}, nil
}

// RemoveChannelLabel implements api.StrictServerInterface.
func (h *Handlers) RemoveChannelLabel(ctx context.Context, r api.RemoveChannelLabelRequestObject) (api.RemoveChannelLabelResponseObject, error) {
	if err := h.parts.Labels.Remove(ctx, uuid.UUID(r.ChannelId), uuid.UUID(r.LabelId)); err != nil {
		return nil, err
	}
	return api.RemoveChannelLabel204Response{}, nil
}

func toLabel(l labels.Label) api.Label {
	return api.Label{Id: types.UUID(l.ID), Name: l.Name}
}

func toLabelList(ls []labels.Label) api.LabelList {
	items := make([]api.Label, len(ls))
	for i, l := range ls {
		items[i] = toLabel(l)
	}
	return api.LabelList{Items: items}
}
