// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/invocationstest"
)

// invoking is a harness whose deliveries to agents are logged in an
// in-memory invocations module.
func invoking(t *testing.T) (*integrationstest.Harness, *invocations.Service, *invocationstest.Store) {
	t.Helper()
	store := invocationstest.NewStore()
	var h *integrationstest.Harness
	inv := invocations.NewService(invocations.Ports{Store: store, Now: func() time.Time { return h.Now }})
	h = integrationstest.NewHarness(t, integrations.WithInvocations(inv))
	return h, inv, store
}

// A delivery to a member service account is logged as its invocation
// with trigger membership, once however often the outbox brings the
// message, and closes as delivered.
func TestAMembersDeliveryIsLoggedAsItsInvocation(t *testing.T) {
	h, _, store := invoking(t)
	grok := newTool(h)
	alice, aliceID := h.Member()
	dm, err := h.Parts.OpenDirect(alice, []uuid.UUID{grok.id})
	if err != nil {
		t.Fatal(err)
	}
	m := h.Post(alice, dm.ID, "summarize the week")
	h.Posted(m)
	h.Posted(m)
	logged := store.Invocations()
	if len(logged) != 1 || !logged[0].Member || logged[0].Trigger != invocations.TriggerMembership || logged[0].AgentID != grok.id ||
		logged[0].AskerID != aliceID || logged[0].MessageID != m.ID || logged[0].Outcome != "" {
		t.Fatalf("logged %+v", logged)
	}
	sent(h, grok.secret)
	if got := store.Invocations()[0]; got.Outcome != invocations.OutcomeDelivered {
		t.Errorf("closed as %q", got.Outcome)
	}
}

// failsOnce is an invocations store whose next opening fails, as a
// connection lost does.
type failsOnce struct {
	*invocationstest.Store
	failed bool
}

func (s *failsOnce) OpenInvocation(ctx context.Context, i invocations.Invocation) error {
	if !s.failed {
		s.failed = true
		return errors.New("connection lost")
	}
	return s.Store.OpenInvocation(ctx, i)
}

// A delivery whose invocation could not be logged is not queued either:
// the event comes again, and the message reaches the account then. A
// delivery alone would be skipped, as one whose call has ended.
func TestADeliveryIsQueuedWithItsInvocationOrNotAtAll(t *testing.T) {
	store := &failsOnce{Store: invocationstest.NewStore()}
	var h *integrationstest.Harness
	inv := invocations.NewService(invocations.Ports{Store: store, Now: func() time.Time { return h.Now }})
	h = integrationstest.NewHarness(t, integrations.WithInvocations(inv))
	grok := newTool(h)
	alice, _ := h.Member()
	dm, err := h.Parts.OpenDirect(alice, []uuid.UUID{grok.id})
	if err != nil {
		t.Fatal(err)
	}
	m := h.Post(alice, dm.ID, "summarize the week")
	if err := h.Webhooks.MessagePosted(t.Context(), dm.ID, m.ID); err == nil {
		t.Fatal("an event whose delivery could not be logged was acknowledged")
	}
	h.Posted(m)
	sent(h, grok.secret)
	if got := store.Invocations(); len(got) != 1 || got[0].Outcome != invocations.OutcomeDelivered {
		t.Errorf("logged %+v; want the one delivery", got)
	}
}

// askExternal opens the invocation of grok, no member of a channel,
// asked by a message there, as chat would have.
func askExternal(
	t *testing.T, h *integrationstest.Harness, inv *invocations.Service, store *invocationstest.Store, agent uuid.UUID,
) (invocations.Invocation, context.Context) {
	t.Helper()
	alice, aliceID := h.Member()
	c := h.Channel(alice, "plans-"+uuid.NewV7().String()[28:], "public")
	m := h.Post(alice, c.ID, "what do you think, @grok?")
	asked := invocations.Invocation{
		ID: uuid.NewV7(), AgentID: agent, AskerID: aliceID, ChannelID: c.ID, MessageID: m.ID, ReplyID: uuid.NewV7(),
		Trigger: invocations.TriggerMention, Hops: 1, Grant: invocations.Grant{Reach: invocations.ReachThread},
		Runtime: invocations.RuntimeExternal, Host: "tool.example.org", CreatedAt: h.Now,
	}
	if err := store.OpenInvocation(t.Context(), asked); err != nil {
		t.Fatal(err)
	}
	// The chat port gives the call its handle as it opens.
	if _, _, err := inv.Issue(t.Context(), asked); err != nil {
		t.Fatal(err)
	}
	h.Posted(m)
	return asked, alice
}

// An external agent that a message asked where it is no member gets its
// envelope: ids, the grant and a read handle that reads, never the text.
// The delivered envelope leaves the call open for the answer.
func TestAnExternalAgentGetsItsEnvelope(t *testing.T) {
	h, inv, store := invoking(t)
	grok := newTool(h)
	asked, _ := askExternal(t, h, inv, store, grok.id)
	payload := sent(h, grok.secret)
	if payload["type"] != "invocation" || payload["version"] != float64(invocations.EnvelopeVersion) ||
		payload["invocationId"] != asked.ID.String() || payload["replyId"] != asked.ReplyID.String() ||
		payload["messageId"] != asked.MessageID.String() || payload["grant"] != "thread" || payload["accountId"] != grok.id.String() {
		t.Errorf("envelope %v", payload)
	}
	if _, ok := payload["markdown"]; ok {
		t.Errorf("an envelope with text: %v", payload)
	}
	token, _ := payload["handle"].(string)
	read, err := inv.Read(t.Context(), token, invocations.HandleCall{Account: grok.id, Live: true})
	if err != nil || read.ID != asked.ID {
		t.Errorf("the handle reads %+v, %v", read, err)
	}
	if got, _ := store.Invocation(t.Context(), asked.ID); got.Outcome != "" {
		t.Errorf("the delivered envelope closed the call as %q", got.Outcome)
	}
}

// An envelope its receiver refuses for good ends the call as
// agentUnreachable with its handle; a call that closed before its
// envelope went sends nothing.
func TestAnEnvelopeThatNeverArrivesEndsTheCall(t *testing.T) {
	h, inv, store := invoking(t)
	grok := newTool(h)
	h.Sender.Answer = func(egress.Request) (egress.Response, error) { return egress.Response{Status: 410}, nil }
	asked, _ := askExternal(t, h, inv, store, grok.id)
	h.DeliverDue()
	got, _ := store.Invocation(t.Context(), asked.ID)
	handle, _, _ := store.HandleOf(t.Context(), asked.ID)
	if got.Outcome != invocations.OutcomeAgentUnreachable || handle.EndedAt.IsZero() {
		t.Errorf("refused for good: %q, handle %+v", got.Outcome, handle)
	}
	h.Sender.Answer = nil
	closed, _ := askExternal(t, h, inv, store, grok.id)
	if err := inv.Close(t.Context(), closed.ID, invocations.OutcomeAnswered); err != nil {
		t.Fatal(err)
	}
	before := len(h.Sender.Requests())
	h.DeliverDue()
	if len(h.Sender.Requests()) != before {
		t.Errorf("an envelope of a closed call went out: %+v", h.Sender.Requests()[before:])
	}
	if d := deliveryOf(t, h, closed.ID); d.Status != egress.DeliverySkipped {
		t.Errorf("the closed call's envelope is %q, not skipped for good", d.Status)
	}
}

// deliveryOf is the delivery of the invocation id.
func deliveryOf(t *testing.T, h *integrationstest.Harness, id uuid.UUID) integrations.Delivery {
	t.Helper()
	hooks, err := h.Store.AccountWebhooks(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, hook := range hooks {
		ds, err := h.Store.Deliveries(t.Context(), hook.ID, uuid.Max(), 100)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range ds {
			if d.InvocationID == id {
				return d
			}
		}
	}
	t.Fatalf("no delivery of %s", id)
	return integrations.Delivery{}
}

// Before its envelope goes out, an agent disabled or a message deleted
// sends nothing, and the call does not stay open for an answer; removing
// the agent's webhook makes it unreachable at once, its handle ended.
func TestAnEnvelopeChecksTheCallAgainBeforeItGoes(t *testing.T) {
	for name, change := range map[string]func(h *integrationstest.Harness, asker context.Context, grok tool, asked invocations.Invocation) error{
		"the agent disabled": func(h *integrationstest.Harness, _ context.Context, grok tool, _ invocations.Invocation) error {
			a := h.ServiceAccounts[grok.id]
			a.Disabled = true
			h.ServiceAccounts[grok.id] = a
			return nil
		},
		"the message deleted": func(h *integrationstest.Harness, asker context.Context, _ tool, asked invocations.Invocation) error {
			return h.Parts.Delete(asker, asked.MessageID)
		},
		"the webhook removed": func(h *integrationstest.Harness, _ context.Context, grok tool, _ invocations.Invocation) error {
			return h.Webhooks.DeleteAccountWebhook(grok.owner, grok.id)
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, inv, store := invoking(t)
			grok := newTool(h)
			asked, asker := askExternal(t, h, inv, store, grok.id)
			if err := change(h, asker, grok, asked); err != nil {
				t.Fatal(err)
			}
			before := len(h.Sender.Requests())
			h.DeliverDue()
			if sent := h.Sender.Requests()[before:]; len(sent) != 0 {
				t.Errorf("an envelope went out: %+v", sent)
			}
			got, _ := store.Invocation(t.Context(), asked.ID)
			handle, _, _ := store.HandleOf(t.Context(), asked.ID)
			if got.Outcome == "" || handle.EndedAt.IsZero() {
				t.Errorf("the call stays open: %q, handle %+v", got.Outcome, handle)
			}
		})
	}
}
