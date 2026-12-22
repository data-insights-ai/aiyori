// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"encoding/json/v2"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/webhooks"
)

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
