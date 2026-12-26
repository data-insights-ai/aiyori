// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"net/http"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// templateKey is an API key of the owner with scopes.
func (w keyWorld) templateKey(t *testing.T, scopes ...string) string {
	t.Helper()
	return w.templateKeyOf(t, identity.Principal{UserID: w.owner, Role: identity.RoleAdmin}, scopes...)
}

// templateKeyOf is one of p's, made in a browser session.
func (w keyWorld) templateKeyOf(t *testing.T, p identity.Principal, scopes ...string) string {
	t.Helper()
	p.SessionID, p.SignedInAt = uuid.NewV7(), time.Now()
	ctx := identity.WithPrincipal(t.Context(), p)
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
	if rec := w.callWith(t, reader, http.MethodGet, "/agent-templates", ""); rec.Code != http.StatusOK {
		t.Errorf("listAgentTemplates: %d %s", rec.Code, rec.Body)
	}
	if rec := w.callWith(t, w.templateKey(t, identity.ScopeWorkflowRead), http.MethodGet, "/agent-templates", ""); rec.Code != http.StatusForbidden {
		t.Errorf("without template:read: %d", rec.Code)
	}
	got := w.tool(t, reader, "call_api", map[string]any{"operation": "getAgentTemplate",
		"arguments": map[string]any{"templateId": "daily-standup"}})
	body, _ := got["body"].(map[string]any)
	if got["status"] != 200.0 || body["definition"] == nil {
		t.Fatalf("getAgentTemplate: %v", got)
	}
	validate := map[string]any{"operation": "validateAgentTemplate",
		"arguments": map[string]any{"body": map[string]any{"definition": body["definition"]}}}
	if refused := w.tool(t, reader, "call_api", validate); refused["status"] != 403.0 {
		t.Errorf("validate without template:write: %v", refused)
	}
	checked := w.tool(t, w.templateKey(t, identity.ScopeTemplateRead, identity.ScopeTemplateWrite), "call_api", validate)
	if answer, _ := checked["body"].(map[string]any); checked["status"] != 200.0 || answer["valid"] != true {
		t.Errorf("validateAgentTemplate: %v", checked)
	}
}

// A written template is created, changed by an admin only with
// template:admin-write, drafted only with the scopes that read what it is
// drafted from, and its policy is the admin scopes'.
func TestWrittenTemplatesTakeTheirScopes(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	bob := identity.Principal{UserID: w.bob, Role: identity.RoleMember}
	writer := w.templateKeyOf(t, bob, identity.ScopeTemplateRead, identity.ScopeTemplateWrite)
	created := w.tool(t, writer, "call_api", map[string]any{"operation": "createAgentTemplate", "arguments": map[string]any{"body": map[string]any{
		"scope": "workspace", "definition": map[string]any{
			"id": "helper", "version": 1, "texts": map[string]any{"en": map[string]any{"title": "Helper", "summary": "Helps", "parameters": map[string]any{}}},
			"parameters": []any{}, "parts": []any{map[string]any{"kind": "agent", "displayName": "Helper", "instructions": "Help."}},
		},
	}}})
	body, _ := created["body"].(map[string]any)
	id, _ := body["id"].(string)
	if created["status"] != 201.0 || id == "" {
		t.Fatalf("createAgentTemplate: %v", created)
	}
	scopes, err := testScopes()
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]string{}
	others := w.adminKey(t, keys, slices.DeleteFunc(scopes.Names(), func(s string) bool {
		return s == identity.ScopeTemplateAdminWrite || s == identity.ScopeTemplateAdminRead
	}))
	admin := w.adminKey(t, keys, []string{identity.ScopeTemplateWrite, identity.ScopeTemplateAdminRead, identity.ScopeTemplateAdminWrite})
	for path, method := range map[string]string{"/agent-template-policy": http.MethodGet, "/agent-templates/" + id: http.MethodDelete} {
		if rec := w.callWith(t, others, method, path, ""); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s with every other scope: %d %s", method, path, rec.Code, rec.Body)
		}
		if rec := w.callWith(t, admin, method, path, ""); rec.Code >= http.StatusBadRequest {
			t.Errorf("%s %s: %d %s", method, path, rec.Code, rec.Body)
		}
	}
	draft := `{"agentId":"` + uuid.NewV7().String() + `"}`
	if rec := w.callWith(t, writer, http.MethodPost, "/agent-template-drafts", draft); rec.Code != http.StatusForbidden {
		t.Errorf("a draft without assistant:read: %d %s", rec.Code, rec.Body)
	}
	reader := w.templateKey(t, identity.ScopeTemplateWrite, identity.ScopeAssistantRead)
	if rec := w.callWith(t, reader, http.MethodPost, "/agent-template-drafts", draft); rec.Code != http.StatusNotFound {
		t.Errorf("a draft of an unknown agent: %d %s", rec.Code, rec.Body)
	}
}
