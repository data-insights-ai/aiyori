// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// An outgoing webhook's firing is an invocation of its account, an agent
// of runtime none (ADR 0040, step 3): logged once however often the
// outbox brings the message, with its asker and conversation, and closed
// as its delivery ended. It sends today's payload, never an envelope.
func TestAnOutgoingWebhooksFiringIsAnInvocationOfItsAgent(t *testing.T) {
	h, _, store := invoking(t)
	alice, c, w := outgoing(h)
	m := h.Post(alice, c.ID, "hello CI")
	h.Posted(m)
	h.Posted(m)
	logged := store.Invocations()
	if len(logged) != 1 {
		t.Fatalf("logged %+v", logged)
	}
	fired := logged[0]
	if fired.AgentID != w.AccountID || fired.AskerID != m.AuthorID || fired.ChannelID != c.ID || fired.MessageID != m.ID ||
		fired.Trigger != invocations.TriggerOutgoingWebhook || fired.Runtime != invocations.RuntimeNone || fired.Hops != 1 || fired.Outcome != "" {
		t.Errorf("logged %+v", fired)
	}
	d := h.Store.AllDeliveries()
	if len(d) != 1 || d[0].InvocationID != fired.ID {
		t.Errorf("deliveries %+v", d)
	}
	h.DeliverDue()
	closed := store.Invocations()[0]
	if closed.Outcome != invocations.OutcomeDelivered {
		t.Errorf("closed as %q", closed.Outcome)
	}
	reqs := h.Sender.Requests()
	if len(reqs) != 1 || string(reqs[0].Body[:25]) != `{"type":"message.posted",` {
		t.Errorf("requests %+v", reqs)
	}
}

// A message as deep in a chain of agents as chat.MaxAgentDepth fires no
// outgoing webhook: its invocation is refused, and its delivery skipped.
func TestAMessageTooDeepFiresNoOutgoingWebhook(t *testing.T) {
	h, _, store := invoking(t)
	alice, c, _ := outgoing(h)
	m, err := h.Parts.Post(alice, c.ID, chat.NewMessage{Markdown: "hello CI", AgentDepth: chat.MaxAgentDepth})
	if err != nil {
		t.Fatal(err)
	}
	h.Posted(m)
	h.Posted(m)
	h.DeliverDue()
	reqs := h.Sender.Requests()
	if len(reqs) != 0 {
		t.Errorf("sent %d", len(reqs))
	}
	logged := store.Invocations()
	if len(logged) != 1 || logged[0].Outcome != invocations.OutcomeRefused {
		t.Errorf("logged %+v", logged)
	}
	d := h.Store.AllDeliveries()
	if len(d) != 1 || d[0].Status != egress.DeliverySkipped {
		t.Errorf("deliveries %+v", d)
	}
}

// Deleting an outgoing webhook (as erasing its creator does) takes its queued deliveries with it, so
// their invocations close as agentUnreachable in the same transaction.
func TestADeletedOutgoingWebhookClosesItsOpenFirings(t *testing.T) {
	h, _, store := invoking(t)
	alice, c, w := outgoing(h)
	h.Posted(h.Post(alice, c.ID, "hello CI"))
	err := h.Service.Delete(alice, integrations.WebhooksEvent(c.ID), w.Integration)
	if err != nil {
		t.Fatal(err)
	}
	logged := store.Invocations()
	if len(logged) != 1 || logged[0].Outcome != invocations.OutcomeAgentUnreachable {
		t.Errorf("logged %+v", logged)
	}
}
