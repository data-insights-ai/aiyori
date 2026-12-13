// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"

	"github.com/bds421/rho-kit/resilience/v2/retry"

	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/webhooks"
)

// outgoing makes a channel of a new owner with an outgoing webhook.
func outgoing(h *integrationstest.Harness, words ...string) (context.Context, chat.ChannelView, integrations.Issued) {
	h.T.Helper()
	alice, _ := h.Member()
	c := h.Channel(alice, "ops", chat.KindPublic)
	w := h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindOutgoing, Name: "CI", URL: "https://ci.example.org/hook", TriggerWords: words})
	return alice, c, w
}

func TestAnOutgoingWebhookReceivesASignedMessage(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, c, w := outgoing(h)
	m := h.Post(alice, c.ID, "hello CI")
	h.Posted(m)
	if n := h.DeliverDue(); n != 1 {
		t.Fatalf("delivered %d", n)
	}
	reqs := h.Sender.Requests()
	if len(reqs) != 1 || reqs[0].URL != "https://ci.example.org/hook" {
		t.Fatalf("requests %+v", reqs)
	}
	r := reqs[0]
	if err := egress.Verify(w.Secret, r.Body, r.Headers[egress.HeaderTimestamp], r.Headers[egress.HeaderSignature], h.Now); err != nil {
		t.Errorf("signature: %v", err)
	}
	err := egress.Verify(w.Secret, append(r.Body, ' '), r.Headers[egress.HeaderTimestamp], r.Headers[egress.HeaderSignature], h.Now)
	if !errors.Is(err, egress.ErrBadSignature) {
		t.Errorf("a changed body verifies: %v", err)
	}
	err = egress.Verify(w.Secret, r.Body, r.Headers[egress.HeaderTimestamp], r.Headers[egress.HeaderSignature], h.Now.Add(6*time.Minute))
	if !errors.Is(err, egress.ErrBadSignature) {
		t.Errorf("a replay after the window verifies: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(r.Body, &payload); err != nil {
		t.Fatal(err)
	}
	if payload["markdown"] != "hello CI" || payload["channelName"] != "ops" || payload["messageId"] != m.ID.String() || payload["type"] != "message.posted" {
		t.Errorf("payload %v", payload)
	}
	d := h.Store.AllDeliveries()
	if len(d) != 1 || d[0].Status != egress.DeliveryDelivered || d[0].Attempts != 1 || d[0].StatusCode != 204 {
		t.Errorf("deliveries %+v", d)
	}
}

func TestAMessageIsQueuedOncePerWebhookAndOnlyWhenTriggered(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, c, _ := outgoing(h, "deploy")
	h.Posted(h.Post(alice, c.ID, "lunch?"))
	m := h.Post(alice, c.ID, "Deploy: prod")
	h.Posted(m)
	h.Posted(m) // the outbox delivers at least once
	if d := h.Store.AllDeliveries(); len(d) != 1 || d[0].MessageID != m.ID {
		t.Errorf("deliveries %+v", d)
	}
}

func TestMessagesOfIntegrationsTriggerNothing(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, c, _ := outgoing(h)
	in := h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindIncoming, Name: "Bot"})
	m, err := h.Receive(t.Context(), in.ID, in.Secret, webhooks.IncomingMessage{Markdown: "built"})
	if err != nil {
		t.Fatal(err)
	}
	h.Posted(m)
	if d := h.Store.AllDeliveries(); len(d) != 0 {
		t.Errorf("a bot's message was queued: %+v", d)
	}
}

func TestAFailedDeliveryIsRetriedWithBackoffAndThenFails(t *testing.T) {
	policy := retry.Policy{MaxRetries: 2, BaseDelay: time.Minute, MaxDelay: time.Hour, Factor: 2, FullJitter: true}
	h := integrationstest.NewHarness(t, integrations.WithRetryPolicy(policy))
	h.Sender.Answer = func(egress.Request) (egress.Response, error) {
		return egress.Response{Status: 503}, nil
	}
	alice, c, _ := outgoing(h)
	h.Posted(h.Post(alice, c.ID, "x"))
	h.DeliverDue()
	d := h.Store.AllDeliveries()[0]
	if d.Status != egress.DeliveryPending || d.Attempts != 1 || !within(d.NextAttemptAt, h.Now, time.Minute) || d.Error != "status 503" {
		t.Fatalf("after one attempt %+v", d)
	}
	h.Now = h.Now.Add(time.Minute)
	h.DeliverDue()
	if d = h.Store.Delivery(d.ID); !within(d.NextAttemptAt, h.Now, 2*time.Minute) {
		t.Errorf("second backoff %v", d.NextAttemptAt)
	}
	h.Now = h.Now.Add(2 * time.Minute)
	h.DeliverDue()
	if d = h.Store.Delivery(d.ID); d.Status != egress.DeliveryFailed || d.Attempts != 3 || d.NextAttemptAt != nil {
		t.Errorf("after the last attempt %+v", d)
	}
	if ev := h.Store.Events(); ev[len(ev)-1].Type != integrations.DeliveryUpdated || ev[len(ev)-1].WebhookID != d.IntegrationID {
		t.Errorf("events %+v", ev)
	}
}

// within reports whether next is a wait of at most bound after now: each
// wait is random up to the policy's backoff (retry.Policy.FullJitter).
func within(next *time.Time, now time.Time, bound time.Duration) bool {
	return next != nil && !next.Before(now) && !next.After(now.Add(bound))
}

// A client error is final; a refused address is retried like no answer,
// so the log does not tell a channel owner that the address is internal.
func TestAClientErrorIsNotRetriedARefusedAddressIs(t *testing.T) {
	for name, c := range map[string]struct {
		answer func(egress.Request) (egress.Response, error)
		want   egress.DeliveryStatus
	}{
		"blocked": {func(egress.Request) (egress.Response, error) { return egress.Response{}, egress.ErrBlocked }, egress.DeliveryPending},
		"404":     {func(egress.Request) (egress.Response, error) { return egress.Response{Status: 404}, nil }, egress.DeliveryFailed},
	} {
		h := integrationstest.NewHarness(t)
		h.Sender.Answer = c.answer
		alice, ch, _ := outgoing(h)
		h.Posted(h.Post(alice, ch.ID, "x"))
		h.DeliverDue()
		if d := h.Store.AllDeliveries()[0]; d.Status != c.want || d.Attempts != 1 {
			t.Errorf("%s: %+v", name, d)
		}
	}
}

func TestADeletedMessageIsSkipped(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, c, _ := outgoing(h)
	m := h.Post(alice, c.ID, "oops")
	h.Posted(m)
	if err := h.Parts.Delete(alice, m.ID); err != nil {
		t.Fatal(err)
	}
	h.DeliverDue()
	if d := h.Store.AllDeliveries()[0]; d.Status != egress.DeliverySkipped || len(h.Sender.Requests()) != 0 {
		t.Errorf("delivery %+v", d)
	}
}

func TestTheAnswerOfAnOutgoingWebhookIsPostedWhereTheMessageWas(t *testing.T) {
	h := integrationstest.NewHarness(t)
	h.Sender.Answer = func(egress.Request) (egress.Response, error) {
		return egress.Response{Status: 200, Body: []byte(`{"text":"build #42 started"}`)}, nil
	}
	alice, c, w := outgoing(h)
	root := h.Post(alice, c.ID, "build please")
	h.Posted(root)
	h.DeliverDue()
	if msgs := h.Messages(alice, c.ID); msgs[0].AuthorID != w.AccountID || msgs[0].Markdown != "build #42 started" {
		t.Errorf("newest message %+v", msgs[0])
	}
	reply, err := h.Parts.Post(alice, c.ID, chat.NewMessage{Markdown: "again", ThreadRootID: root.ID})
	if err != nil {
		t.Fatal(err)
	}
	h.Posted(reply)
	h.DeliverDue()
	replies, err := h.Parts.Replies(alice, root.ID, uuid.UUID{}, 10)
	if err != nil || len(replies.Items) != 2 || replies.Items[0].AuthorID != w.AccountID {
		t.Errorf("thread %+v, %v", replies.Items, err)
	}
}

func TestTheDeliveryLogIsForOwnersNewestFirst(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, c, w := outgoing(h)
	bob, bobID := h.Member()
	if _, err := h.Parts.AddMember(alice, c.ID, bobID); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		h.Posted(h.Post(alice, c.ID, "x"))
	}
	page, err := h.Webhooks.WebhookDeliveries(alice, w.ID, uuid.UUID{}, 2)
	if err != nil || len(page.Items) != 2 || page.Next != page.Items[1].ID || page.Items[0].ID.Compare(page.Items[1].ID) < 0 {
		t.Fatalf("page %+v, %v", page, err)
	}
	rest, _ := h.Webhooks.WebhookDeliveries(alice, w.ID, page.Next, 2)
	if len(rest.Items) != 1 || rest.Next != (uuid.UUID{}) {
		t.Errorf("last page %+v", rest)
	}
	if _, err := h.Webhooks.WebhookDeliveries(bob, w.ID, uuid.UUID{}, 2); !errors.Is(err, integrations.ErrForbidden) {
		t.Errorf("a member reads the log: %v", err)
	}
}

// A webhook whose receiver is paused keeps its attempts and tells the
// channel once that it waits, not at every pause; a day later it fails.
func TestAPausedReceiverHoldsADeliveryForADay(t *testing.T) {
	h := integrationstest.NewHarness(t)
	h.Sender.Answer = func(egress.Request) (egress.Response, error) { return egress.Response{}, egress.ErrReceiverDown }
	alice, c, _ := outgoing(h)
	h.Posted(h.Post(alice, c.ID, "x"))
	h.DeliverDue()
	d := h.Store.AllDeliveries()[0]
	if d.Status != egress.DeliveryPending || d.Attempts != 0 || d.NextAttemptAt == nil {
		t.Fatalf("after the first pause %+v", d)
	}
	events := len(h.Store.Events())
	h.Now = *d.NextAttemptAt
	h.DeliverDue()
	if d = h.Store.Delivery(d.ID); d.Attempts != 0 || len(h.Store.Events()) != events {
		t.Errorf("a second pause: %+v, %d events after %d", d, len(h.Store.Events()), events)
	}
	h.Now = d.CreatedAt.Add(egress.MaxPausedAge)
	h.DeliverDue()
	if d = h.Store.Delivery(d.ID); d.Status != egress.DeliveryFailed || len(h.Store.Events()) == events {
		t.Errorf("a day later: %+v", d)
	}
}

// A round goes on while deliveries are due: a webhook is free for its next
// delivery once its last one is finished (egress.InTurns keeps two of one
// webhook from running at once).
func TestARoundSendsWhatIsDue(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, c, _ := outgoing(h)
	h.Webhook(alice, c.ID, integrations.NewWebhook{Kind: integrations.KindOutgoing, Name: "Other", URL: "https://other.example.org/hook"})
	for range 3 {
		h.Posted(h.Post(alice, c.ID, "hello"))
	}
	if n := h.DeliverDue(); n != 6 {
		t.Fatalf("a round delivered %d, want three of each webhook", n)
	}
	if n := h.DeliverDue(); n != 0 {
		t.Errorf("the next round delivered %d", n)
	}
}
