// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"encoding/json/v2"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/webhooks"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// ListWebhooks implements api.StrictServerInterface.
func (h *Handlers) ListWebhooks(ctx context.Context, r api.ListWebhooksRequestObject) (api.ListWebhooksResponseObject, error) {
	list, err := h.webhooks.Webhooks(ctx, uuid.UUID(r.ChannelId))
	if err != nil {
		return nil, err
	}
	out := api.ListWebhooks200JSONResponse{Items: make([]api.Webhook, len(list))}
	for n, i := range list {
		out.Items[n] = toWebhook(i)
	}
	return out, nil
}

// CreateWebhook implements api.StrictServerInterface.
func (h *Handlers) CreateWebhook(ctx context.Context, r api.CreateWebhookRequestObject) (api.CreateWebhookResponseObject, error) {
	in := integrations.NewWebhook{Kind: integrations.Kind(r.Body.Kind), Name: r.Body.Name}
	if r.Body.Url != nil {
		in.URL = *r.Body.Url
	}
	if r.Body.TriggerWords != nil {
		in.TriggerWords = *r.Body.TriggerWords
	}
	in.Overrides = r.Body.AllowOverrides != nil && *r.Body.AllowOverrides
	in.BearerToken = r.Body.BearerToken
	issued, err := h.webhooks.CreateWebhook(ctx, uuid.UUID(r.ChannelId), in)
	if err != nil {
		return nil, err
	}
	return api.CreateWebhook201JSONResponse(toIssuedWebhook(issued)), nil
}

// UpdateWebhook implements api.StrictServerInterface.
func (h *Handlers) UpdateWebhook(ctx context.Context, r api.UpdateWebhookRequestObject) (api.UpdateWebhookResponseObject, error) {
	i, err := h.webhooks.UpdateWebhook(ctx, uuid.UUID(r.WebhookId), integrations.WebhookChange{
		URL: r.Body.Url, TriggerWords: r.Body.TriggerWords, Overrides: r.Body.AllowOverrides, BearerToken: r.Body.BearerToken,
	})
	if err != nil {
		return nil, err
	}
	return api.UpdateWebhook200JSONResponse(toWebhook(i)), nil
}

// DeleteWebhook implements api.StrictServerInterface.
func (h *Handlers) DeleteWebhook(ctx context.Context, r api.DeleteWebhookRequestObject) (api.DeleteWebhookResponseObject, error) {
	if err := h.webhooks.DeleteWebhook(ctx, uuid.UUID(r.WebhookId)); err != nil {
		return nil, err
	}
	return api.DeleteWebhook204Response{}, nil
}

// RotateWebhookSecret implements api.StrictServerInterface.
func (h *Handlers) RotateWebhookSecret(ctx context.Context, r api.RotateWebhookSecretRequestObject) (api.RotateWebhookSecretResponseObject, error) {
	issued, err := h.webhooks.RotateWebhookSecret(ctx, uuid.UUID(r.WebhookId))
	if err != nil {
		return nil, err
	}
	return api.RotateWebhookSecret200JSONResponse(toIssuedWebhook(issued)), nil
}

// ResumeWebhook implements api.StrictServerInterface.
func (h *Handlers) ResumeWebhook(ctx context.Context, r api.ResumeWebhookRequestObject) (api.ResumeWebhookResponseObject, error) {
	i, err := h.webhooks.ResumeWebhook(ctx, uuid.UUID(r.WebhookId))
	if err != nil {
		return nil, err
	}
	return api.ResumeWebhook200JSONResponse(toWebhook(i)), nil
}

// ListWebhookDeliveries implements api.StrictServerInterface.
func (h *Handlers) ListWebhookDeliveries(ctx context.Context, r api.ListWebhookDeliveriesRequestObject) (api.ListWebhookDeliveriesResponseObject, error) {
	before, err := paging.Cursor(r.Params.Cursor, integrations.ErrInvalidInput)
	if err != nil {
		return nil, err
	}
	page, err := h.webhooks.WebhookDeliveries(ctx, uuid.UUID(r.WebhookId), before, limit(r.Params.Limit))
	if err != nil {
		return nil, err
	}
	return api.ListWebhookDeliveries200JSONResponse(toDeliveries(page)), nil
}

func incoming(b *api.WebhookMessage) (webhooks.IncomingMessage, error) {
	var in webhooks.IncomingMessage
	switch {
	case b.Markdown != nil:
		in.Markdown = *b.Markdown
	case b.Text != nil:
		in.Markdown = *b.Text
	}
	if b.ThreadRootId != nil {
		in.ThreadRootID = uuid.UUID(*b.ThreadRootId)
	}
	if b.Files != nil {
		for _, f := range *b.Files {
			ref := webhooks.FileRef{URL: f.Url}
			if f.Name != nil {
				ref.Name = *f.Name
			}
			in.Files = append(in.Files, ref)
		}
	}
	if b.Attachments != nil {
		in.Cards = toCards(*b.Attachments)
	}
	// icon_url is never fetched (the contract says why).
	if b.Username != nil {
		in.Persona.Name = *b.Username
	}
	if b.IconEmoji != nil {
		in.Persona.Emoji = *b.IconEmoji
	}
	if b.Interaction != nil {
		interaction, err := toInteraction(*b.Interaction)
		if err != nil {
			return webhooks.IncomingMessage{}, err
		}
		in.Interaction = &interaction
	}
	return in, nil
}

// toInteraction checks the contract's buttons and form as chat does for
// every sender.
func toInteraction(in api.NewInteraction) (chat.NewInteraction, error) {
	raw, err := json.Marshal(in.Ui)
	if err != nil {
		return chat.NewInteraction{}, err
	}
	ui, err := rich.ParseUI(raw)
	if err != nil {
		return chat.NewInteraction{}, err
	}
	out := chat.NewInteraction{UI: ui, PerPerson: in.PerPerson != nil && *in.PerPerson}
	if in.People != nil {
		for _, id := range *in.People {
			out.People = append(out.People, uuid.UUID(id))
		}
	}
	return out, nil
}
