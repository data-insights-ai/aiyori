// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the operations of the "compliance" tag:
// retention policies, a person's data export and account deletion.
package httpapi

import (
	"context"
	"errors"
	"net/http"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/compliance"
)

// Handlers implements the compliance part of api.StrictServerInterface.
type Handlers struct {
	service *compliance.Service
}

// NewHandlers answers with service.
func NewHandlers(service *compliance.Service) *Handlers { return &Handlers{service: service} }

func (h *Handlers) policy(p compliance.Policy) api.RetentionPolicy {
	f := h.service.Fixed()
	return api.RetentionPolicy{
		MessageDays: p.MessageDays, NotificationReadDays: p.NotificationReadDays, NotificationDays: p.NotificationDays,
		AssistantRunDays: int(f.RunRetention / compliance.Day), AuditDays: int(f.AuditRetention / compliance.Day),
	}
}

// GetRetentionPolicy implements api.StrictServerInterface.
func (h *Handlers) GetRetentionPolicy(ctx context.Context, _ api.GetRetentionPolicyRequestObject) (api.GetRetentionPolicyResponseObject, error) {
	p, err := h.service.Policy(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetRetentionPolicy200JSONResponse(h.policy(p)), nil
}

// SetRetentionPolicy implements api.StrictServerInterface.
func (h *Handlers) SetRetentionPolicy(ctx context.Context, r api.SetRetentionPolicyRequestObject) (api.SetRetentionPolicyResponseObject, error) {
	b := r.Body
	p, err := h.service.SetPolicy(ctx, compliance.Policy{
		MessageDays: b.MessageDays, NotificationReadDays: b.NotificationReadDays, NotificationDays: b.NotificationDays,
	})
	if err != nil {
		return nil, err
	}
	return api.SetRetentionPolicy200JSONResponse(h.policy(p)), nil
}

func channelRetention(c compliance.ChannelRetention) api.ChannelRetention {
	return api.ChannelRetention{ChannelId: types.UUID(c.ChannelID), MessageDays: c.MessageDays, EffectiveDays: c.EffectiveDays}
}

// GetChannelRetention implements api.StrictServerInterface.
func (h *Handlers) GetChannelRetention(ctx context.Context, r api.GetChannelRetentionRequestObject) (api.GetChannelRetentionResponseObject, error) {
	c, err := h.service.ChannelRetention(ctx, uuid.UUID(r.ChannelId))
	if err != nil {
		return nil, err
	}
	return api.GetChannelRetention200JSONResponse(channelRetention(c)), nil
}

// SetChannelRetention implements api.StrictServerInterface.
func (h *Handlers) SetChannelRetention(ctx context.Context, r api.SetChannelRetentionRequestObject) (api.SetChannelRetentionResponseObject, error) {
	c, err := h.service.SetChannelRetention(ctx, uuid.UUID(r.ChannelId), r.Body.MessageDays)
	if err != nil {
		return nil, err
	}
	return api.SetChannelRetention200JSONResponse(channelRetention(c)), nil
}

// DeleteMyAccount implements api.StrictServerInterface.
func (h *Handlers) DeleteMyAccount(ctx context.Context, _ api.DeleteMyAccountRequestObject) (api.DeleteMyAccountResponseObject, error) {
	kept, err := h.service.DeleteMyAccount(ctx)
	if err != nil {
		return nil, err
	}
	return api.DeleteMyAccount200JSONResponse(erasure(kept)), nil
}

// DeleteUser implements api.StrictServerInterface.
func (h *Handlers) DeleteUser(ctx context.Context, r api.DeleteUserRequestObject) (api.DeleteUserResponseObject, error) {
	kept, err := h.service.DeleteAccount(ctx, uuid.UUID(r.UserId))
	if err != nil {
		return nil, err
	}
	return api.DeleteUser200JSONResponse(erasure(kept)), nil
}

// erasure names what legal holds kept of an erased account.
func erasure(kept []compliance.Kept) api.AccountErasure {
	out := api.AccountErasure{Kept: make([]api.HeldForErasure, len(kept))}
	for i, k := range kept {
		out.Kept[i] = api.HeldForErasure{Item: api.HeldForErasureItem(k.Item), Count: k.Count}
	}
	return out
}

// Status maps the module's errors to HTTP statuses.
func Status(err error) (int, bool) {
	switch {
	case errors.Is(err, compliance.ErrInvalidInput):
		return http.StatusUnprocessableEntity, true
	case errors.Is(err, compliance.ErrNotFound):
		return http.StatusNotFound, true
	}
	return 0, false
}

// Detail reports whether an error's text may be shown: it names the field.
func Detail(err error) bool { return errors.Is(err, compliance.ErrInvalidInput) }
