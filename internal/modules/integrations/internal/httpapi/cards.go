// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/maybe"
)

// toCards reads Mattermost's and Slack's message attachments as chat's
// cards; rich.CheckCards trims them and drops what it cannot use. Their
// images, fallback, ts, mrkdwn_in and actions are left (the contract says
// why).
func toCards(in []api.WebhookCard) []rich.Card {
	out := make([]rich.Card, len(in))
	for i, a := range in {
		out[i] = rich.Card{
			Color: maybe.Value(a.Color), Pretext: maybe.Value(a.Pretext), AuthorName: maybe.Value(a.AuthorName), AuthorLink: maybe.Value(a.AuthorLink),
			Title: maybe.Value(a.Title), TitleLink: maybe.Value(a.TitleLink), Text: maybe.Value(a.Text), Footer: maybe.Value(a.Footer),
		}
		if a.Fields != nil {
			for _, f := range *a.Fields {
				out[i].Fields = append(out[i].Fields, rich.CardField{Title: maybe.Value(f.Title), Value: maybe.Value(f.Value), Short: maybe.Value(f.Short)})
			}
		}
	}
	return out
}
