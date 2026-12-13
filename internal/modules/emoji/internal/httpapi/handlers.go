// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the emoji module's operations and declares its
// personal data. Its errors are chat's, which chat's status mapping
// answers.
package httpapi

import (
	"context"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji"
)

// imagePolicy is the Content-Security-Policy of an image served as it was
// uploaded, as chat serves attachments: nothing in it may load or run.
const imagePolicy = "default-src 'none'; sandbox"

// Handlers implements api.EmojiOperations.
type Handlers struct {
	service *emoji.Service
}

// NewHandlers answers with service.
func NewHandlers(service *emoji.Service) *Handlers { return &Handlers{service: service} }

// ListCustomEmoji implements api.EmojiOperations.
func (h *Handlers) ListCustomEmoji(ctx context.Context, r api.ListCustomEmojiRequestObject) (api.ListCustomEmojiResponseObject, error) {
	list, next, canAdd, err := h.service.List(ctx, maybe.Value(r.Params.Cursor), maybe.Value(r.Params.Limit))
	if err != nil {
		return nil, err
	}
	out := api.CustomEmojiList{Items: make([]api.CustomEmoji, len(list)), CanAdd: canAdd, NextCursor: maybe.Of(next)}
	for i, e := range list {
		out.Items[i] = toCustomEmoji(e)
	}
	return api.ListCustomEmoji200JSONResponse(out), nil
}

// AddCustomEmoji implements api.EmojiOperations. The service names the
// type from the bytes, never from the client's Content-Type.
func (h *Handlers) AddCustomEmoji(ctx context.Context, r api.AddCustomEmojiRequestObject) (api.AddCustomEmojiResponseObject, error) {
	e, err := h.service.Add(ctx, r.Name, r.Body)
	if err != nil {
		return nil, err
	}
	return api.AddCustomEmoji201JSONResponse(toCustomEmoji(e)), nil
}

// DeleteCustomEmoji implements api.EmojiOperations.
func (h *Handlers) DeleteCustomEmoji(ctx context.Context, r api.DeleteCustomEmojiRequestObject) (api.DeleteCustomEmojiResponseObject, error) {
	if err := h.service.Delete(ctx, r.Name); err != nil {
		return nil, err
	}
	return api.DeleteCustomEmoji204Response{}, nil
}

// GetCustomEmojiImage implements api.EmojiOperations: an image the
// service decoded at upload, served inline with the headers of an
// attachment.
func (h *Handlers) GetCustomEmojiImage(ctx context.Context, r api.GetCustomEmojiImageRequestObject) (api.GetCustomEmojiImageResponseObject, error) {
	still := r.Params.Still != nil && *r.Params.Still
	_, contentType, body, err := h.service.Image(ctx, r.Name, still)
	if err != nil {
		return nil, err
	}
	return api.GetCustomEmojiImage200AsteriskResponse{
		Body: body, ContentType: contentType,
		Headers: api.GetCustomEmojiImage200ResponseHeaders{
			XContentTypeOptions: "nosniff", ContentSecurityPolicy: imagePolicy,
			// The URL names the emoji's id (v), which a new upload changes.
			CacheControl: "private, max-age=86400",
		},
	}, nil
}

func toCustomEmoji(e emoji.CustomEmoji) api.CustomEmoji {
	return api.CustomEmoji{
		Id: types.UUID(e.ID), Name: e.Name, ContentType: api.CustomEmojiContentType(e.ContentType), Animated: e.Animated,
		CreatedBy: types.UUID(e.CreatedBy), CreatedAt: e.CreatedAt,
	}
}
