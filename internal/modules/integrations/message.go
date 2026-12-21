// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrations

import (
	"encoding/json/jsontext"
	"encoding/json/v2"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/reactions"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
)

// WebhookMessage is the message a body in today's incoming webhook
// payload describes, as a workflow's post step posts it (docs/explanation/workflows.md,
// "Steps"): its text, its cards, buttons and a form, and the display
// name and emoji it asks to show under, which only a webhook trigger that
// allows overrides takes (PersonaOf). What would name a target is left
// out, since data never chooses one: the people who may answer, a
// thread, files to fetch.
type WebhookMessage struct {
	Markdown    string
	Cards       []rich.Card
	Interaction *chat.NewInteraction
	Persona     chat.Persona
}

// incomingBody is the part of the incoming webhook payload a workflow's
// post takes; the rest of a body is ignored.
type incomingBody struct {
	Markdown    *string `json:"markdown"`
	Text        *string `json:"text"`
	Username    string  `json:"username"`
	IconEmoji   string  `json:"icon_emoji"`
	Attachments []struct {
		Color      string           `json:"color"`
		Pretext    string           `json:"pretext"`
		AuthorName string           `json:"author_name"`
		AuthorLink string           `json:"author_link"`
		Title      string           `json:"title"`
		TitleLink  string           `json:"title_link"`
		Text       string           `json:"text"`
		Footer     string           `json:"footer"`
		Fields     []rich.CardField `json:"fields"`
	} `json:"attachments"`
	Interaction *struct {
		UI        jsontext.Value `json:"ui"`
		PerPerson bool           `json:"perPerson"`
	} `json:"interaction"`
}

// ParseWebhookMessage reads a body as today's incoming webhook payload;
// ErrInvalidInput for one that is no such message or whose buttons and
// form chat's catalog refuses.
func ParseWebhookMessage(raw []byte) (WebhookMessage, error) {
	var b incomingBody
	if err := json.Unmarshal(raw, &b); err != nil {
		return WebhookMessage{}, Invalid("body", "an incoming webhook's message")
	}
	out := WebhookMessage{Persona: chat.Persona{Name: b.Username, Emoji: b.IconEmoji}}
	switch {
	case b.Markdown != nil:
		out.Markdown = *b.Markdown
	case b.Text != nil:
		out.Markdown = *b.Text
	}
	for _, a := range b.Attachments {
		out.Cards = append(out.Cards, rich.Card{
			Color: a.Color, Pretext: a.Pretext, AuthorName: a.AuthorName, AuthorLink: a.AuthorLink,
			Title: a.Title, TitleLink: a.TitleLink, Text: a.Text, Fields: a.Fields, Footer: a.Footer,
		})
	}
	if b.Interaction != nil {
		ui, err := rich.ParseUI(b.Interaction.UI)
		if err != nil {
			return WebhookMessage{}, Invalid("interaction", err.Error())
		}
		out.Interaction = &chat.NewInteraction{UI: ui, PerPerson: b.Interaction.PerPerson}
	}
	return out, nil
}

// PersonaOf is the name and icon a webhook's message shows under: none
// unless the webhook allows overrides and the message names a display
// name, as in Mattermost, where an icon alone keeps the webhook's name.
// The icon is one emoji or a custom emoji's ":name:"; anything else
// (Slack's ":ghost:" names of standard emoji, which Aiyori does not map)
// leaves the icon out rather than refusing the message. An icon URL is
// never taken (the contract's icon_url says why).
func PersonaOf(allowed bool, asked chat.Persona) (*chat.Persona, error) {
	if !allowed || asked.Name == "" {
		return nil, nil
	}
	name, err := NormalizeText("username", asked.Name, 1, 80)
	if err != nil {
		return nil, err
	}
	out := &chat.Persona{Name: name}
	if e, ok := reactions.NormalizeEmoji(asked.Emoji); ok {
		out.Emoji = e
	} else if reactions.CustomEmojiToken(asked.Emoji) {
		out.Emoji = asked.Emoji
	}
	return out, nil
}
