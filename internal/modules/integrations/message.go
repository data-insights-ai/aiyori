// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrations

import (
	"encoding/json/jsontext"
	"encoding/json/v2"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
)

// WebhookMessage is the message a body in today's incoming webhook
// payload describes, as a workflow's post step posts it (docs/explanation/workflows.md,
// "Steps"): its text, its cards, and buttons and a form. What would name
// a target is left out, since data never chooses one: the people who
// may answer, a thread, files to fetch, a display name.
type WebhookMessage struct {
	Markdown    string
	Cards       []rich.Card
	Interaction *chat.NewInteraction
}

// incomingBody is the part of the incoming webhook payload a workflow's
// post takes; the rest of a body is ignored.
type incomingBody struct {
	Markdown    *string `json:"markdown"`
	Text        *string `json:"text"`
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
	var out WebhookMessage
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
