// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"net/http"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// templateKey is an API key of the owner with scopes.
func (w keyWorld) templateKey(t *testing.T, scopes ...string) string {
	t.Helper()
	ctx := identity.WithPrincipal(t.Context(),
		identity.Principal{UserID: w.owner, Role: identity.RoleAdmin, SessionID: uuid.NewV7(), SignedInAt: time.Now()})
	issued, err := w.app.parts.Keys.CreateMyAPIKey(ctx, identity.NewAPIKey{Name: "templates", Scopes: scopes})
	if err != nil {
		t.Fatal(err)
	}
	return issued.Token
}

// The templates are read with template:read and checked with
// template:write, over HTTP with an API key and through MCP's call_api.
func TestTemplatesWorkWithAnAPIKeyAndThroughMCP(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	reader := w.templateKey(t, identity.ScopeTemplateRead)
	if rec := w.callWith(t, reader, http.MethodGet, "/assistant-templates", ""); rec.Code != http.StatusOK {
		t.Errorf("listAssistantTemplates: %d %s", rec.Code, rec.Body)
	}
	if rec := w.callWith(t, w.templateKey(t, identity.ScopeWorkflowRead), http.MethodGet, "/assistant-templates", ""); rec.Code != http.StatusForbidden {
		t.Errorf("without template:read: %d", rec.Code)
	}
	got := w.tool(t, reader, "call_api", map[string]any{"operation": "getAssistantTemplate",
		"arguments": map[string]any{"templateId": "daily-standup"}})
	body, _ := got["body"].(map[string]any)
	if got["status"] != 200.0 || body["definition"] == nil {
		t.Fatalf("getAssistantTemplate: %v", got)
	}
	validate := map[string]any{"operation": "validateAssistantTemplate",
		"arguments": map[string]any{"body": map[string]any{"definition": body["definition"]}}}
	if refused := w.tool(t, reader, "call_api", validate); refused["status"] != 403.0 {
		t.Errorf("validate without template:write: %v", refused)
	}
	checked := w.tool(t, w.templateKey(t, identity.ScopeTemplateRead, identity.ScopeTemplateWrite), "call_api", validate)
	if answer, _ := checked["body"].(map[string]any); checked["status"] != 200.0 || answer["valid"] != true {
		t.Errorf("validateAssistantTemplate: %v", checked)
	}
}
