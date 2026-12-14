// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks_test

import (
	"context"
	"encoding/json/v2"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
)

// tool is a person's service account with a webhook, and its secret.
type tool struct {
	owner   context.Context
	ownerID uuid.UUID
	id      uuid.UUID
	secret  string
}

func newTool(h *integrationstest.Harness) tool {
	h.T.Helper()
	owner, ownerID := h.Member()
	id := h.ServiceAccount(&ownerID)
	issued, _, err := h.Webhooks.SetAccountWebhook(owner, id, toolURL, nil)
	if err != nil {
		h.T.Fatal(err)
	}
	return tool{owner: owner, ownerID: ownerID, id: id, secret: issued.Secret}
}

// sent delivers what is due, one request, and reads what the tool got.
func sent(h *integrationstest.Harness, secret string) map[string]any {
	h.T.Helper()
	before := len(h.Sender.Requests())
	h.DeliverDue()
	reqs := h.Sender.Requests()
	if len(reqs) != before+1 || reqs[before].URL != toolURL {
		h.T.Fatalf("requests %+v", reqs)
	}
	r := reqs[before]
	err := egress.Verify(secret, r.Body, r.Headers[egress.HeaderTimestamp], r.Headers[egress.HeaderSignature], h.Now)
	if err != nil {
		h.T.Errorf("signature: %v", err)
	}
	var payload map[string]any
	err = json.Unmarshal(r.Body, &payload)
	if err != nil {
		h.T.Fatal(err)
	}
	return payload
}

func TestADirectMessageReachesTheAccountsTool(t *testing.T) {
	h := integrationstest.NewHarness(t)
	grok := newTool(h)
	alice, aliceID := h.Member()
	dm, err := h.Parts.OpenDirect(alice, []uuid.UUID{grok.id})
	if err != nil {
		t.Fatal(err)
	}
	m := h.Post(alice, dm.ID, "summarize the week")
	h.Posted(m)
	h.Posted(m) // the outbox delivers at least once
	payload := sent(h, grok.secret)
	if payload["type"] != "direct_message" || payload["messageId"] != m.ID.String() || payload["authorId"] != aliceID.String() ||
		payload["accountId"] != grok.id.String() || payload["channelId"] != dm.ID.String() {
		t.Errorf("payload %v", payload)
	}
	if _, ok := payload["markdown"]; ok {
		t.Errorf("text without a key that reads it: %v", payload)
	}
	events := h.Store.Events()
	last := events[len(events)-1]
	if last.Type != integrations.DeliveryUpdated || last.Topic != chat.UserTopic(grok.ownerID) || last.ChannelID != (uuid.UUID{}) {
		t.Errorf("the delivery's event %+v", last)
	}
}

func TestTheTextComesOnlyWhileAKeyReadsTheConversation(t *testing.T) {
	h := integrationstest.NewHarness(t)
	grok := newTool(h)
	alice, _ := h.Member()
	dm, err := h.Parts.OpenDirect(alice, []uuid.UUID{grok.id})
	if err != nil {
		t.Fatal(err)
	}
	h.KeyReads[grok.id] = []uuid.UUID{dm.ID}
	h.Posted(h.Post(alice, dm.ID, "summarize the week"))
	payload := sent(h, grok.secret)
	if payload["markdown"] != "summarize the week" {
		t.Errorf("payload %v", payload)
	}
}

func TestAMentionAndAThreadReplyReachTheAccount(t *testing.T) {
	h := integrationstest.NewHarness(t)
	grok := newTool(h)
	c := h.Channel(grok.owner, "ops", chat.KindPrivate)
	_, err := h.Parts.AddMember(grok.owner, c.ID, grok.id)
	if err != nil {
		t.Fatal(err)
	}
	h.Posted(h.Post(grok.owner, c.ID, "no one in particular"))
	m := h.Post(grok.owner, c.ID, "<@"+grok.id.String()+"> what broke?")
	h.Posted(m)
	payload := sent(h, grok.secret)
	if payload["type"] != "mention" || payload["messageId"] != m.ID.String() {
		t.Errorf("mention payload %v", payload)
	}

	// The account answers in the thread, as its tool does with its key,
	// and so follows it.
	_, err = h.Parts.Post(integrations.AsAccount(t.Context(), grok.id), c.ID, chat.NewMessage{Markdown: "the cache", ThreadRootID: m.ID})
	if err != nil {
		t.Fatal(err)
	}
	reply, err := h.Parts.Post(grok.owner, c.ID, chat.NewMessage{Markdown: "which one?", ThreadRootID: m.ID})
	if err != nil {
		t.Fatal(err)
	}
	h.Posted(reply)
	payload = sent(h, grok.secret)
	if payload["type"] != "thread_reply" || payload["threadRootId"] != m.ID.String() {
		t.Errorf("reply payload %v", payload)
	}
}

func TestNothingReachesAnAccountOutsideTheConversationOrFromItself(t *testing.T) {
	h := integrationstest.NewHarness(t)
	grok := newTool(h)
	c := h.Channel(grok.owner, "ops", chat.KindPublic)
	h.Posted(h.Post(grok.owner, c.ID, "<@"+grok.id.String()+"> are you there?"))
	dm, err := h.Parts.OpenDirect(grok.owner, []uuid.UUID{grok.id})
	if err != nil {
		t.Fatal(err)
	}
	own, err := h.Parts.Post(integrations.AsAccount(t.Context(), grok.id), dm.ID, chat.NewMessage{Markdown: "done"})
	if err != nil {
		t.Fatal(err)
	}
	h.Posted(own)
	d := h.Store.AllDeliveries()
	if len(d) != 0 {
		t.Errorf("deliveries %+v", d)
	}
}

func TestADisabledAccountsDeliveryIsSkipped(t *testing.T) {
	h := integrationstest.NewHarness(t)
	grok := newTool(h)
	alice, _ := h.Member()
	dm, err := h.Parts.OpenDirect(alice, []uuid.UUID{grok.id})
	if err != nil {
		t.Fatal(err)
	}
	h.Posted(h.Post(alice, dm.ID, "hello"))
	u := h.ServiceAccounts[grok.id]
	u.Disabled = true
	h.ServiceAccounts[grok.id] = u
	h.DeliverDue()
	d := h.Store.AllDeliveries()
	if len(d) != 1 || d[0].Status != egress.DeliverySkipped || len(h.Sender.Requests()) != 0 {
		t.Errorf("deliveries %+v", d)
	}
}

// Another tool or an assistant writing to the account sends nothing, so
// two tools cannot answer each other forever and an assistant's streamed
// answer sends no call per change.
func TestNothingReachesAnAccountFromAnotherAccountOrAnAssistant(t *testing.T) {
	h := integrationstest.NewHarness(t)
	grok := newTool(h)
	other := h.ServiceAccount(nil)
	helper := h.ServiceAccount(nil)
	delete(h.ServiceAccounts, helper)
	h.Assistants[helper] = true
	c := h.Channel(grok.owner, "ops", chat.KindPrivate)
	for _, id := range []uuid.UUID{grok.id, other, helper} {
		_, err := h.Parts.AddMember(grok.owner, c.ID, id)
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, author := range []uuid.UUID{other, helper} {
		m, err := h.Parts.Post(integrations.AsAccount(t.Context(), author), c.ID, chat.NewMessage{Markdown: "<@" + grok.id.String() + "> over to you"})
		if err != nil {
			t.Fatal(err)
		}
		h.Posted(m)
	}
	d := h.Store.AllDeliveries()
	if len(d) != 0 {
		t.Errorf("deliveries %+v", d)
	}
}

func TestTheWorkspacesAccountsDeliveryIsToldToTheAdmins(t *testing.T) {
	h := integrationstest.NewHarness(t)
	admin, _ := h.Admin()
	bot := h.ServiceAccount(nil)
	issued, _, err := h.Webhooks.SetAccountWebhook(admin, bot, toolURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	alice, _ := h.Member()
	dm, err := h.Parts.OpenDirect(alice, []uuid.UUID{bot})
	if err != nil {
		t.Fatal(err)
	}
	h.Posted(h.Post(alice, dm.ID, "hello"))
	sent(h, issued.Secret)
	events := h.Store.Events()
	last := events[len(events)-1]
	if last.Type != integrations.DeliveryUpdated || last.Topic != identity.AdminsTopic || last.AccountID != bot || last.ChannelID != (uuid.UUID{}) {
		t.Errorf("the delivery's event %+v", last)
	}
}
