// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the integrations operations of api/openapi.yaml
// (tag "integrations") by calling the integrations service.
package httpapi

import (
	"context"
	"errors"
	"net/http"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/slashcommands"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/webhooks"
)

// Handlers implements the integrations part of api.StrictServerInterface.
type Handlers struct {
	service  *integrations.Service
	webhooks *webhooks.Service
	commands *slashcommands.Service
	// message shows a posted message as the API does; chat's adapter has
	// it, and app hands it over, so no adapter imports another.
	message func(context.Context, chat.MessageView) api.Message
	// runtimes tell a hosted agent the caller manages from no agent; nil:
	// none is.
	runtimes identity.RuntimeTeller
}

// NewHandlers returns the handlers on the module's core, its webhooks and
// its slash commands; runtimes answer whether an id is a hosted agent.
func NewHandlers(
	service *integrations.Service, hooks *webhooks.Service, commands *slashcommands.Service,
	message func(context.Context, chat.MessageView) api.Message, runtimes identity.RuntimeTeller,
) *Handlers {
	return &Handlers{service: service, webhooks: hooks, commands: commands, message: message, runtimes: runtimes}
}

// Status maps an integrations error to its HTTP status; false for any
// other error.
func Status(err error) (int, bool) {
	switch {
	case errors.Is(err, integrations.ErrNotFound):
		return http.StatusNotFound, true
	case errors.Is(err, integrations.ErrForbidden):
		return http.StatusForbidden, true
	case errors.Is(err, integrations.ErrInvalidInput):
		return http.StatusUnprocessableEntity, true
	case errors.Is(err, integrations.ErrConflict):
		return http.StatusConflict, true
	case errors.Is(err, integrations.ErrBadToken):
		return http.StatusUnauthorized, true
	case errors.Is(err, integrations.ErrRateLimited):
		return http.StatusTooManyRequests, true
	case errors.Is(err, integrations.ErrUnavailable):
		return http.StatusBadGateway, true
	}
	return 0, false
}

// Detail reports whether err's text may go to the client: it names a
// field, a clashing state, which command did not answer or why a message
// was refused.
func Detail(err error) bool {
	return errors.Is(err, integrations.ErrInvalidInput) || errors.Is(err, integrations.ErrConflict) || errors.Is(err, integrations.ErrUnavailable) ||
		errors.Is(err, integrations.ErrNotifyAllRefused)
}

func limit(l *int) int {
	if l == nil {
		return 0
	}
	return *l
}

func optional[T comparable](v T) *T {
	var zero T
	if v == zero {
		return nil
	}
	return &v
}

func toWebhook(i integrations.Integration) api.Webhook {
	words := i.TriggerWords
	if words == nil {
		words = []string{}
	}
	return api.Webhook{
		Id: types.UUID(i.ID), Kind: api.WebhookKind(i.Kind), ChannelId: types.UUID(i.ChannelID), Name: i.Name,
		AccountId: types.UUID(i.AccountID), Url: optional(i.URL), TriggerWords: words, Privileged: i.Privileged, AllowOverrides: i.Overrides,
		CreatedBy: types.UUID(i.CreatedBy), CreatedAt: i.CreatedAt, PausedAt: i.PausedAt, BearerTokenSet: i.Bearer != nil,
	}
}

func toIssuedWebhook(i integrations.Issued) api.IssuedWebhook {
	return api.IssuedWebhook{Webhook: toWebhook(i.Integration), Secret: i.Secret, Url: optional(i.URL), SigningSecret: optional(i.SigningSecret)}
}

func toCommand(i integrations.Integration) api.SlashCommand {
	return api.SlashCommand{
		Id: types.UUID(i.ID), Name: i.Name, Description: i.Description, ArgumentHint: i.ArgumentHint, Url: i.URL,
		Visibility: api.CommandVisibility(i.Visibility), AccountId: types.UUID(i.AccountID), BearerTokenSet: i.Bearer != nil,
		CreatedBy: types.UUID(i.CreatedBy), CreatedAt: i.CreatedAt,
	}
}

func toDeliveries(page chat.Page[integrations.Delivery]) api.DeliveryList {
	out := api.DeliveryList{Items: make([]api.Delivery, len(page.Items))}
	for n, d := range page.Items {
		out.Items[n] = api.Delivery{
			Id: types.UUID(d.ID), Status: api.DeliveryStatus(d.Status), Attempts: d.Attempts, StatusCode: optional(d.StatusCode),
			Error: optional(d.Error), NextAttemptAt: d.NextAttemptAt, CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt,
		}
		if d.MessageID != (uuid.UUID{}) {
			out.Items[n].MessageId = new(types.UUID(d.MessageID))
		}
		if d.AnsweredBy != (uuid.UUID{}) {
			out.Items[n].AnsweredBy = new(types.UUID(d.AnsweredBy))
		}
	}
	if page.Next != (uuid.UUID{}) {
		out.NextCursor = new(page.Next.String())
	}
	return out
}
