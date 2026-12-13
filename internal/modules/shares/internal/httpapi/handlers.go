// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the shares module's operations
// (api/modules/shares.yaml).
package httpapi

import (
	"context"
	"errors"
	"net/http"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/shares"
)

// Handlers answer the shares fragment's operations (api.SharesOperations).
type Handlers struct{ service *shares.Service }

// NewHandlers answers through service.
func NewHandlers(service *shares.Service) *Handlers { return &Handlers{service} }

var _ api.SharesOperations = (*Handlers)(nil)

// Status maps the module's errors to an HTTP status.
func Status(err error) (int, bool) {
	switch {
	case errors.Is(err, shares.ErrNotFound):
		return http.StatusNotFound, true
	case errors.Is(err, shares.ErrForbidden):
		return http.StatusForbidden, true
	case errors.Is(err, shares.ErrInvalidInput):
		return http.StatusUnprocessableEntity, true
	case errors.Is(err, shares.ErrConflict):
		return http.StatusConflict, true
	case errors.Is(err, shares.ErrBadToken):
		return http.StatusUnauthorized, true
	case errors.Is(err, shares.ErrRateLimited):
		return http.StatusTooManyRequests, true
	case errors.Is(err, shares.ErrUnavailable):
		return http.StatusBadGateway, true
	}
	return 0, false
}

// Detail reports whether err's text may go to the client: it names a
// field, a clashing state or what the other side did not do.
func Detail(err error) bool {
	return errors.Is(err, shares.ErrInvalidInput) || errors.Is(err, shares.ErrConflict) || errors.Is(err, shares.ErrUnavailable)
}

// GetChannelShare implements api.SharesOperations.
func (h *Handlers) GetChannelShare(ctx context.Context, r api.GetChannelShareRequestObject) (api.GetChannelShareResponseObject, error) {
	sh, shared, err := h.service.ChannelShare(ctx, uuid.UUID(r.ChannelId))
	if err != nil {
		return nil, err
	}
	if !shared {
		return api.GetChannelShare200JSONResponse{}, nil
	}
	share := toShare(sh)
	return api.GetChannelShare200JSONResponse{Share: &share}, nil
}

// CreateChannelShare implements api.SharesOperations.
func (h *Handlers) CreateChannelShare(ctx context.Context, r api.CreateChannelShareRequestObject) (api.CreateChannelShareResponseObject, error) {
	issued, err := h.service.CreateShare(ctx, uuid.UUID(r.ChannelId))
	if err != nil {
		return nil, err
	}
	return api.CreateChannelShare201JSONResponse{Share: toShare(issued.Share), Code: issued.Code, Url: issued.URL}, nil
}

// AcceptChannelShare implements api.SharesOperations.
func (h *Handlers) AcceptChannelShare(ctx context.Context, r api.AcceptChannelShareRequestObject) (api.AcceptChannelShareResponseObject, error) {
	sh, err := h.service.AcceptShare(ctx, uuid.UUID(r.ChannelId), shares.AcceptShare{URL: r.Body.Url, Code: r.Body.Code})
	if err != nil {
		return nil, err
	}
	return api.AcceptChannelShare201JSONResponse(toShare(sh)), nil
}

// DeleteChannelShare implements api.SharesOperations.
func (h *Handlers) DeleteChannelShare(ctx context.Context, r api.DeleteChannelShareRequestObject) (api.DeleteChannelShareResponseObject, error) {
	if err := h.service.DeleteShare(ctx, uuid.UUID(r.ChannelId)); err != nil {
		return nil, err
	}
	return api.DeleteChannelShare204Response{}, nil
}

// ListChannelShares implements api.SharesOperations.
func (h *Handlers) ListChannelShares(ctx context.Context, _ api.ListChannelSharesRequestObject) (api.ListChannelSharesResponseObject, error) {
	list, err := h.service.Shares(ctx)
	if err != nil {
		return nil, err
	}
	out := api.ListChannelShares200JSONResponse{Items: make([]api.ChannelShare, len(list))}
	for i, sh := range list {
		out.Items[i] = toShare(sh)
	}
	return out, nil
}

func toShare(sh shares.Share) api.ChannelShare {
	out := api.ChannelShare{
		Id: types.UUID(sh.ID), ChannelId: types.UUID(sh.ChannelID), State: api.ChannelShareState(sh.State),
		CreatedAt: sh.CreatedAt, ConnectedAt: sh.ConnectedAt, FailedDeliveries: sh.FailedDeliveries, WaitingDeliveries: sh.WaitingDeliveries,
	}
	if sh.State == shares.ShareInvited {
		out.ExpiresAt = sh.ExpiresAt
	}
	if sh.AccountID != (uuid.UUID{}) {
		out.AccountId = new(types.UUID(sh.AccountID))
		out.PeerName, out.PeerUrl = new(sh.PeerName), new(sh.PeerURL)
	}
	return out
}
