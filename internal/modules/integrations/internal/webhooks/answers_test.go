// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks_test

import (
	"encoding/json/v2"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/webhooks"
)

const deployForm = `{"components":[
	{"id":"root","component":"Column","children":["reason","ok"]},
	{"id":"reason","component":"TextField","label":"Reason","name":"reason"},
	{"id":"ok","component":"Button","label":"Approve","action":"approve"}
]}`

// An incoming webhook posts a form; an answer goes signed to its action
// URL with who gave it, and the URL's answer closes the form and replies
// in its thread.
func TestAnAnswerToAWebhooksFormReachesItsActionURLSigned(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, _ := h.Member()
	bob, bobID := h.Member()
	c := h.Channel(alice, "ops", chat.KindPublic)
	if _, err := h.Parts.Join(bob, c.ID); err != nil {
		t.Fatal(err)
	}
	w := h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Deploy", URL: "https://deploy.example.org/answers"})
	ui, err := rich.ParseUI([]byte(deployForm))
	if err != nil {
		t.Fatal(err)
	}
	m, err := h.Receive(t.Context(), w.ID, w.Secret, webhooks.IncomingMessage{Markdown: "Deploy 1.4?", Interaction: &chat.NewInteraction{UI: ui}})
	if err != nil || m.Interaction == nil {
		t.Fatalf("receive: %+v, %v", m, err)
	}
	if _, err := h.Parts.AnswerInteraction(bob, m.ID, "approve", map[string]rich.FieldValue{"reason": {Text: "tested"}}); err != nil {
		t.Fatal(err)
	}
	h.Sender.Answer = func(egress.Request) (egress.Response, error) {
		return egress.Response{Status: 200, Body: []byte(`{"markdown":"Deploying","ui":` + deployForm + `,"closed":true}`)}, nil
	}
	for range 2 { // the outbox may hand the event over twice
		h.Heard(chat.InteractionAnswered, chat.Event{ChannelID: c.ID, MessageID: m.ID, UserID: bobID})
	}
	if n := h.DeliverDue(); n != 1 {
		t.Fatalf("delivered %d, want the answer once", n)
	}
	r := h.Sender.Requests()[0]
	if r.URL != "https://deploy.example.org/answers" {
		t.Errorf("sent to %s", r.URL)
	}
	if err := egress.Verify(w.SigningSecret, r.Body, r.Headers[egress.HeaderTimestamp], r.Headers[egress.HeaderSignature], h.Now); err != nil {
		t.Errorf("signature: %v", err)
	}
	var payload struct {
		Type      string `json:"type"`
		MessageID string `json:"messageId"`
		Answer    struct {
			UserID string                     `json:"userId"`
			Action string                     `json:"action"`
			Values map[string]rich.FieldValue `json:"values"`
		} `json:"answer"`
	}
	if err := json.Unmarshal(r.Body, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Type != "interaction.answered" || payload.MessageID != m.ID.String() || payload.Answer.UserID != bobID.String() ||
		payload.Answer.Action != "approve" || payload.Answer.Values["reason"].Text != "tested" {
		t.Errorf("payload %+v", payload)
	}
	d := h.Store.AllDeliveries()
	if len(d) != 1 || d[0].Status != egress.DeliveryDelivered || d[0].AnsweredBy != bobID || d[0].Error != "" {
		t.Errorf("deliveries %+v", d)
	}
	replies, err := h.Parts.Replies(alice, m.ID, uuid.UUID{}, 10)
	if err != nil || len(replies.Items) != 1 || replies.Items[0].Markdown != "Deploying" {
		t.Errorf("replies %+v (%v)", replies.Items, err)
	}
}

// A message no incoming webhook with an action URL posted queues nothing,
// and an answer erased before it is sent is skipped.
func TestOnlyTheWebhookThatPostedGetsTheAnswer(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, aliceID := h.Member()
	c := h.Channel(alice, "ops", chat.KindPublic)
	h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Deploy", URL: "https://deploy.example.org/answers"})
	ui, err := rich.ParseUI([]byte(deployForm))
	if err != nil {
		t.Fatal(err)
	}
	m, err := h.Parts.Post(alice, c.ID, chat.NewMessage{Interaction: &chat.NewInteraction{UI: ui, PerPerson: true}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Parts.AnswerInteraction(alice, m.ID, "approve", nil); err != nil {
		t.Fatal(err)
	}
	if err := h.Webhooks.InteractionAnswered(t.Context(), c.ID, m.ID, aliceID); err != nil {
		t.Fatal(err)
	}
	if d := h.Store.AllDeliveries(); len(d) != 0 {
		t.Errorf("a person's form queued %+v", d)
	}
	if _, err := rich.ParseUI([]byte(`{"components":[{"id":"root","component":"Script"}]}`)); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("a component outside the catalog: %v", err)
	}
}

// An answer to a copied incoming webhook's message from before the copy
// goes to its action URL from here; one its workflow posted after is the
// workflow's to send, so the URL gets each answer once.
func TestACopiedWebhooksAnswersGoOnce(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, aliceID := h.Member()
	c := h.Channel(alice, "ops", chat.KindPublic)
	w := h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Deploy", URL: "https://deploy.example.org/answers"})
	ui, err := rich.ParseUI([]byte(deployForm))
	if err != nil {
		t.Fatal(err)
	}
	before, err := h.Receive(t.Context(), w.ID, w.Secret, webhooks.IncomingMessage{Markdown: "Deploy 1.4?", Interaction: &chat.NewInteraction{UI: ui}})
	if err != nil {
		t.Fatal(err)
	}
	h.Now = h.Now.Add(time.Minute)
	if err := h.Service.MarkCopied(t.Context(), w.ID); err != nil {
		t.Fatal(err)
	}
	after, err := h.Parts.Post(integrations.AsAccount(t.Context(), w.AccountID), c.ID,
		chat.NewMessage{Markdown: "Deploy 1.5?", Interaction: &chat.NewInteraction{UI: ui}})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []uuid.UUID{before.ID, after.ID} {
		if _, err := h.Parts.AnswerInteraction(alice, m, "approve", nil); err != nil {
			t.Fatal(err)
		}
		if err := h.Webhooks.InteractionAnswered(t.Context(), c.ID, m, aliceID); err != nil {
			t.Fatal(err)
		}
	}
	d := h.Store.AllDeliveries()
	if len(d) != 1 || d[0].MessageID != before.ID {
		t.Errorf("deliveries %+v", d)
	}
}
