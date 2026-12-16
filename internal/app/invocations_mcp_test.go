// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"context"
	"net/http"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// agentWebhook is the webhook every service account sends to.
type agentWebhook struct{}

func (agentWebhook) WebhookOf(context.Context, uuid.UUID) (string, bool, error) {
	return "agent.example", false, nil
}

// An outside agent mentioned where it is no member reads the message over
// MCP only with its call's read handle in Aiyori-Invocation: the endpoint
// hands the header to the operation it calls, and the key alone reads
// nothing there (ADR 0040).
func TestAnOutsideAgentReadsOverMCPWithItsHandle(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	svc := w.invocations(t)
	svc.UseWebhooks(agentWebhook{})
	session := identity.WithPrincipal(t.Context(), identity.Principal{UserID: w.owner, Role: identity.RoleAdmin, SessionID: uuid.NewV7(), SignedInAt: time.Now()})
	agent, err := w.app.parts.ServiceAccounts.CreateServiceAccount(session, serviceaccounts.NewServiceAccount{DisplayName: "Helper", Personal: new(true)})
	if err != nil {
		t.Fatal(err)
	}
	key, err := w.app.parts.ServiceAccounts.CreateServiceAccountKey(session, agent.ID,
		identity.NewAPIKey{Name: "helper", Scopes: []string{identity.ScopeChatRead}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.OptIn(session, agent.ID, invocations.EnvelopeVersion)
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.SetMentionWithoutMembership(session, true)
	if err != nil {
		t.Fatal(err)
	}
	m, err := w.app.chatParts.Messages.Post(session, w.private, chat.NewMessage{Markdown: "<@" + agent.ID.String() + "> have a look"})
	if err != nil {
		t.Fatal(err)
	}
	calls, err := svc.ExternalOf(t.Context(), m.ID)
	if err != nil || len(calls) != 1 {
		t.Fatalf("the external calls of the mention: %+v, %v", calls, err)
	}
	handed, ok, err := svc.Hand(t.Context(), calls[0].ID)
	if err != nil || !ok {
		t.Fatalf("the envelope: %v, %v", ok, err)
	}
	read := func(header string) map[string]any {
		code, out := w.rpcWith(t, "Bearer "+key.Token, header, "tools/call",
			map[string]any{"name": "call_api", "arguments": map[string]any{"operation": "getMessage", "arguments": map[string]any{"messageId": m.ID.String()}}})
		result, isResult := out["result"].(map[string]any)
		if code != http.StatusOK || !isResult {
			t.Fatalf("%d %v", code, out)
		}
		return toolAnswer(result)
	}
	if got := read(""); got["status"] != 404.0 {
		t.Errorf("the key alone: %v, want 404", got["status"])
	}
	if got := read(handed.Token); got["status"] != 200.0 {
		t.Errorf("with the handle: %v, want 200", got)
	}
}

// invocations is the invocations module's service of the app.
func (w keyWorld) invocations(t *testing.T) *invocations.Service {
	t.Helper()
	for _, b := range w.app.features {
		if s, ok := b.Offers.(*invocations.Service); ok {
			return s
		}
	}
	t.Fatal("no invocations module")
	return nil
}
