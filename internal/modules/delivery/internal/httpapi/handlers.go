// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the delivery module's operations
// (api/modules/delivery.yaml) and maps its errors.
package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/digest"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/push"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Handlers implements api.DeliveryOperations. An operation that changes
// the caller's choice answers with their notification settings, which
// hold it, as notify answers them (settings).
type Handlers struct {
	push     *push.Service
	digest   *digest.Service
	settings func(context.Context) (api.NotificationSettings, error)
}

var _ api.DeliveryOperations = (*Handlers)(nil)

// NewHandlers returns the handlers on the module's push and digest parts.
func NewHandlers(push *push.Service, digest *digest.Service, settings func(context.Context) (api.NotificationSettings, error)) *Handlers {
	return &Handlers{push: push, digest: digest, settings: settings}
}

// Status maps a delivery error to its HTTP status; false for any other.
func Status(err error) (int, bool) {
	switch {
	case errors.Is(err, delivery.ErrNotFound):
		return http.StatusNotFound, true
	case errors.Is(err, delivery.ErrInvalidInput):
		return http.StatusUnprocessableEntity, true
	case errors.Is(err, delivery.ErrConflict):
		return http.StatusConflict, true
	case errors.Is(err, delivery.ErrRateLimited):
		return http.StatusTooManyRequests, true
	}
	return 0, false
}

// Detail reports whether err's text may go to the client: it names a
// field or what the server lacks.
func Detail(err error) bool {
	return errors.Is(err, delivery.ErrInvalidInput) || errors.Is(err, delivery.ErrConflict)
}

// answer is the caller's settings after a change that err reports.
func (h *Handlers) answer(ctx context.Context, err error) (api.NotificationSettings, error) {
	if err != nil {
		return api.NotificationSettings{}, err
	}
	return h.settings(ctx)
}

// GetDeliveryOptions implements api.DeliveryOperations.
func (h *Handlers) GetDeliveryOptions(ctx context.Context, _ api.GetDeliveryOptionsRequestObject) (api.GetDeliveryOptionsResponseObject, error) {
	o, err := h.push.Options(ctx)
	if err != nil {
		return nil, err
	}
	out := api.GetDeliveryOptions200JSONResponse{Push: o.Push, Mail: o.Mail}
	if o.PublicKey != "" {
		out.PublicKey = new(o.PublicKey)
	}
	return out, nil
}

// TurnOnPush implements api.DeliveryOperations.
func (h *Handlers) TurnOnPush(ctx context.Context, _ api.TurnOnPushRequestObject) (api.TurnOnPushResponseObject, error) {
	s, err := h.answer(ctx, h.push.SetPush(ctx, true))
	if err != nil {
		return nil, err
	}
	return api.TurnOnPush200JSONResponse(s), nil
}

// TurnOffPush implements api.DeliveryOperations.
func (h *Handlers) TurnOffPush(ctx context.Context, _ api.TurnOffPushRequestObject) (api.TurnOffPushResponseObject, error) {
	s, err := h.answer(ctx, h.push.SetPush(ctx, false))
	if err != nil {
		return nil, err
	}
	return api.TurnOffPush200JSONResponse(s), nil
}

// SetPushDelay implements api.StrictServerInterface.
func (h *Handlers) SetPushDelay(ctx context.Context, req api.SetPushDelayRequestObject) (api.SetPushDelayResponseObject, error) {
	d, _ := notify.PushDelayOf(string(req.Body.Delay)) // the contract checked the name
	s, err := h.answer(ctx, h.push.SetPushDelay(ctx, d))
	if err != nil {
		return nil, err
	}
	return api.SetPushDelay200JSONResponse(s), nil
}

// SendTestPush implements api.StrictServerInterface.
func (h *Handlers) SendTestPush(ctx context.Context, _ api.SendTestPushRequestObject) (api.SendTestPushResponseObject, error) {
	results, err := h.push.SendTest(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]api.PushTestDevice, len(results))
	for i, r := range results {
		items[i] = api.PushTestDevice{SubscriptionId: types.UUID(r.SubscriptionID), Status: api.PushTestDeviceStatus(r.Status)}
	}
	return api.SendTestPush200JSONResponse{Items: items}, nil
}

// ListPushSubscriptions implements api.DeliveryOperations.
func (h *Handlers) ListPushSubscriptions(ctx context.Context, _ api.ListPushSubscriptionsRequestObject) (api.ListPushSubscriptionsResponseObject, error) {
	subs, err := h.push.Subscriptions(ctx)
	if err != nil {
		return nil, err
	}
	out := api.ListPushSubscriptions200JSONResponse{Items: make([]api.PushSubscription, len(subs))}
	for i, sub := range subs {
		out.Items[i] = toSubscription(sub)
	}
	return out, nil
}

// CreatePushSubscription implements api.DeliveryOperations.
func (h *Handlers) CreatePushSubscription(ctx context.Context, req api.CreatePushSubscriptionRequestObject) (api.CreatePushSubscriptionResponseObject, error) {
	sub, err := h.push.Subscribe(ctx, push.SubscriptionInput{
		Endpoint: req.Body.Endpoint, P256dh: req.Body.Keys.P256dh, Auth: req.Body.Keys.Auth,
		Withdraws: req.Body.Withdraws != nil && *req.Body.Withdraws})
	if err != nil {
		return nil, err
	}
	return api.CreatePushSubscription200JSONResponse(toSubscription(sub)), nil
}

// DeletePushSubscription implements api.DeliveryOperations.
func (h *Handlers) DeletePushSubscription(ctx context.Context, req api.DeletePushSubscriptionRequestObject) (api.DeletePushSubscriptionResponseObject, error) {
	if err := h.push.Unsubscribe(ctx, uuid.UUID(req.SubscriptionId)); err != nil {
		return nil, err
	}
	return api.DeletePushSubscription204Response{}, nil
}

// SetDigest implements api.DeliveryOperations.
func (h *Handlers) SetDigest(ctx context.Context, req api.SetDigestRequestObject) (api.SetDigestResponseObject, error) {
	hour, missed := -1, time.Duration(0)
	if req.Body.Hour != nil {
		hour = *req.Body.Hour
	}
	if req.Body.Missed != nil {
		missed, _ = notify.MissedEvery(string(*req.Body.Missed)) // the contract checked the name
	}
	s, err := h.answer(ctx, h.digest.SetDigest(ctx, hour, missed))
	if err != nil {
		return nil, err
	}
	return api.SetDigest200JSONResponse(s), nil
}

// EndDigest implements api.DeliveryOperations.
func (h *Handlers) EndDigest(ctx context.Context, _ api.EndDigestRequestObject) (api.EndDigestResponseObject, error) {
	s, err := h.answer(ctx, h.digest.EndDigest(ctx))
	if err != nil {
		return nil, err
	}
	return api.EndDigest200JSONResponse(s), nil
}

// ConfirmDigest implements api.DeliveryOperations.
func (h *Handlers) ConfirmDigest(ctx context.Context, req api.ConfirmDigestRequestObject) (api.ConfirmDigestResponseObject, error) {
	s, err := h.answer(ctx, h.digest.ConfirmDigest(ctx, req.Body.Token))
	if err != nil {
		return nil, err
	}
	return api.ConfirmDigest200JSONResponse(s), nil
}

func toSubscription(sub delivery.Subscription) api.PushSubscription {
	return api.PushSubscription{Id: types.UUID(sub.ID), Endpoint: sub.Endpoint, CreatedAt: sub.CreatedAt, RenewedAt: sub.RenewedAt}
}
