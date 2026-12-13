// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
)

// a2aWorld is the key world with the organization's assistant, a member
// of the key's channel and of another one.
func a2aWorld(t *testing.T) (keyWorld, uuid.UUID) {
	t.Helper()
	w := newKeyWorld(t)
	admin := identity.WithPrincipal(t.Context(), identity.Principal{UserID: w.owner, Role: identity.RoleAdmin, SessionID: uuid.NewV7(), SignedInAt: time.Now()})
	// The organization's assistant is an account of kind assistant; its
	// model and instructions are the assistant module's, which A2A does not
	// read.
	helperAccount := serviceaccounts.NewAssistantAccount{ID: uuid.NewV7(), DisplayName: "Helper", CreatedBy: w.owner}
	a, err := w.app.parts.ServiceAccounts.CreateAssistantAccount(admin, helperAccount)
	if err != nil {
		t.Fatal(err)
	}
	for _, ch := range []uuid.UUID{w.allowed, w.other} {
		if _, err := w.app.chatParts.Channels.AddMember(admin, ch, a.ID); err != nil {
			t.Fatal(err)
		}
	}
	return w, a.ID
}

// sendA2A sends SendMessage to the assistant's A2A endpoint with token.
func sendA2A(t *testing.T, w keyWorld, token string, assistantID uuid.UUID, contextID string) map[string]any {
	t.Helper()
	body := `{"jsonrpc":"2.0","id":1,"method":"SendMessage","params":{"message":{"messageId":"m1","role":"ROLE_USER","contextId":"` + contextID +
		`","parts":[{"text":"Summarize the week."}]},"configuration":{"returnImmediately":true}}}`
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, endpointPath(t, "callAssistantA2A", assistantID.String()), strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("A2A-Version", "1.0")
	rec := httptest.NewRecorder()
	w.app.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// An outside agent calls the assistant with a key limited to channels: in
// the key's channel the message asks it and the task is the answer; in
// another channel, or the direct conversation the key cannot open, it is
// refused, and nothing is posted there.
func TestAnOutsideAgentReachesTheAssistantOnlyInItsKeysChannels(t *testing.T) {
	t.Parallel()
	w, helper := a2aWorld(t)
	ok := sendA2A(t, w, w.token, helper, "channel:"+w.allowed.String())
	result, _ := ok["result"].(map[string]any)
	task, _ := result["task"].(map[string]any)
	if task == nil || ok["error"] != nil {
		t.Fatalf("in the key's channel: %v", ok)
	}
	status, _ := task["status"].(map[string]any)
	if status["state"] != "TASK_STATE_SUBMITTED" || !strings.HasPrefix(task["contextId"].(string), "thread:"+w.allowed.String()+":") {
		t.Errorf("task %v", task)
	}
	for name, contextID := range map[string]string{"another channel": "channel:" + w.other.String(), "the direct conversation": ""} {
		refused := sendA2A(t, w, w.token, helper, contextID)
		e, _ := refused["error"].(map[string]any)
		if e == nil || refused["result"] != nil {
			t.Errorf("%s: %v", name, refused)
		}
	}
	other := w.callWith(t, w.adminToken, http.MethodGet, "/channels/"+w.other.String()+"/messages", "")
	if strings.Contains(other.Body.String(), "Summarize the week") {
		t.Error("the refused message was posted")
	}
}

// The card and the endpoint take only API keys.
func TestTheAgentEndpointsTakeOnlyAPIKeys(t *testing.T) {
	t.Parallel()
	w, helper := a2aWorld(t)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, endpointPath(t, "getAssistantAgentCard", helper.String()), nil)
	rec := httptest.NewRecorder()
	w.app.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("without a key: %d", rec.Code)
	}
	req.Header.Set("Authorization", "Bearer "+w.token)
	rec = httptest.NewRecorder()
	w.app.handler.ServeHTTP(rec, req)
	card, endpoint := rec.Body.String(), "https://chat.example"+endpointPath(t, "callAssistantA2A", helper.String())
	if rec.Code != http.StatusOK || !strings.Contains(card, `"protocolBinding":"JSONRPC"`) || !strings.Contains(card, endpoint) {
		t.Errorf("card %d: %s", rec.Code, rec.Body)
	}
}
