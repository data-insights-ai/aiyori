// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
)

func TestEveryErrorHasItsStatus(t *testing.T) {
	for err, want := range map[error]int{
		integrations.ErrNotFound:     http.StatusNotFound,
		integrations.ErrForbidden:    http.StatusForbidden,
		integrations.ErrInvalidInput: http.StatusUnprocessableEntity,
		integrations.ErrConflict:     http.StatusConflict,
		integrations.ErrBadToken:     http.StatusUnauthorized,
		integrations.ErrRateLimited:  http.StatusTooManyRequests,
		integrations.ErrUnavailable:  http.StatusBadGateway,
	} {
		if got, ok := Status(fmt.Errorf("wrapped: %w", err)); !ok || got != want {
			t.Errorf("%v: %d, want %d", err, got, want)
		}
	}
	if _, ok := Status(egress.ErrBlocked); ok {
		t.Error("a refused address answers with a status of its own; it should stay a 500 or an input error")
	}
	if Detail(integrations.ErrBadToken) {
		t.Error("a token error shows its text")
	}
}

func TestMarkdownWinsOverSlacksText(t *testing.T) {
	md, text := "**md**", "text"
	if got, _ := incoming(&api.WebhookMessage{Markdown: &md, Text: &text}); got.Markdown != md {
		t.Errorf("markdown %q", got.Markdown)
	}
	if got, _ := incoming(&api.WebhookMessage{Text: &text}); got.Markdown != text {
		t.Errorf("text %q", got.Markdown)
	}
}

func TestAnAssistantsPrivateAnswerNamesItAndItsProblem(t *testing.T) {
	id := uuid.NewV7()
	got := toCommandResult(module.SlashResult{Visibility: module.SlashPrivate, AssistantID: id, Problem: "empty"})
	if got.Markdown == nil || *got.Markdown != "" || got.AssistantId == nil || uuid.UUID(*got.AssistantId) != id ||
		got.Problem == nil || *got.Problem != api.CommandProblemEmpty || got.MessageId != nil {
		t.Errorf("%+v", got)
	}
	public := toCommandResult(module.SlashResult{Visibility: module.SlashPublic})
	if public.Markdown != nil || public.AssistantId != nil || public.Problem != nil {
		t.Errorf("public %+v", public)
	}
}

func TestAWebhooksFormOutsideTheCatalogIsRefused(t *testing.T) {
	ui := api.InteractiveUI{Components: []api.InteractiveComponent{{Id: "root", Component: "Frame"}}}
	if _, err := incoming(&api.WebhookMessage{Interaction: &api.NewInteraction{Ui: ui}}); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("a component outside the catalog: %v", err)
	}
	label, action := "OK", "ok"
	ui = api.InteractiveUI{Components: []api.InteractiveComponent{
		{Id: "root", Component: api.InteractiveComponentComponentButton, Label: &label, Action: &action},
	}}
	got, err := incoming(&api.WebhookMessage{Interaction: &api.NewInteraction{Ui: ui}})
	if err != nil || got.Interaction == nil || got.Interaction.UI.Components[0].Action != "ok" {
		t.Errorf("a button: %+v, %v", got.Interaction, err)
	}
}

// Slack's and Mattermost's attachments are cards, files are fetched by
// URL, and the images of a card are not kept.
func TestAttachmentsAreCardsAndFilesAreFetched(t *testing.T) {
	title, link, icon := "Build 42", "https://ci.example.org/42", "https://ci.example.org/icon.png"
	got, err := incoming(&api.WebhookMessage{
		Files:       &[]api.WebhookFile{{Url: "https://ci.example.org/log.txt"}},
		Attachments: &[]api.WebhookCard{{Title: &title, TitleLink: &link, AuthorIcon: &icon, Fields: &[]api.WebhookCardField{{Title: &title, Short: new(true)}}}},
	})
	if err != nil || len(got.Files) != 1 || len(got.Cards) != 1 {
		t.Fatalf("message %+v, %v", got, err)
	}
	if c := got.Cards[0]; c.Title != title || c.TitleLink != link || !c.Fields[0].Short {
		t.Errorf("card %+v", c)
	}
}
