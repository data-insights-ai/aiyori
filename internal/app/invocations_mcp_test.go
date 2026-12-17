// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
)

// presenting is chat's invocations port that notes the read handle the
// caller presents whenever chat asks for an agent that is no member,
// which is where the invocations module checks it (Presented).
type presenting struct {
	*chattest.Invocations
	mu        sync.Mutex
	presented []string
}

func (p *presenting) Open(ctx context.Context, agentID, channelID uuid.UUID) ([]chat.Invocation, error) {
	caller, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	p.presented = append(p.presented, caller.Invocation)
	p.mu.Unlock()
	return p.Invocations.Open(ctx, agentID, channelID)
}

// An outside agent's MCP call hands the read handle it presents in
// Aiyori-Invocation to the operation it calls, where chat asks the
// invocations module about an agent that is no member (ADR 0040); without
// the header it presents none. The module's own tests decide what a
// handle then reads.
func TestAnMCPCallHandsItsReadHandleToTheOperation(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	port := &presenting{Invocations: &chattest.Invocations{}}
	w.app.chats.SetInvocations(port)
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
	m, err := w.app.chatParts.Messages.Post(session, w.private, chat.NewMessage{Markdown: "where the agent is no member"})
	if err != nil {
		t.Fatal(err)
	}
	for _, handle := range []string{"", "the-handle"} {
		code, out := w.rpcWith(t, "Bearer "+key.Token, handle, "tools/call", map[string]any{"name": "call_api",
			"arguments": map[string]any{"operation": "getMessage", "arguments": map[string]any{"messageId": m.ID.String()}}})
		result, isResult := out["result"].(map[string]any)
		if code != http.StatusOK || !isResult || toolAnswer(result)["status"] != 404.0 {
			t.Errorf("handle %q: %d %v, want the operation's 404", handle, code, out)
		}
	}
	port.mu.Lock()
	defer port.mu.Unlock()
	if len(port.presented) != 2 || port.presented[0] != "" || port.presented[1] != "the-handle" {
		t.Errorf("the operation saw the handles %q, want none and then the-handle", port.presented)
	}
}
