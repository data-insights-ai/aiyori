// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
)

// imported is a shipped template's definition as a file holds it.
func imported(t *testing.T, h *Handlers, id string) map[string]any {
	t.Helper()
	got, err := h.GetAgentTemplate(member(), api.GetAgentTemplateRequestObject{TemplateId: id})
	apitest.Answer(t, got)
	if err != nil {
		t.Fatal(err)
	}
	return asFile(t, got.(api.GetAgentTemplate200JSONResponse).Definition)
}

func asFile(t *testing.T, def api.AgentTemplateDefinition) map[string]any {
	t.Helper()
	raw, err := json.Marshal(def)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// What getAgentTemplate gives createAgentTemplate takes, every shipped
// one, and it is then listed, changed and deleted, each answer as the
// contract has it.
func TestAnExportedTemplateIsImported(t *testing.T) {
	h, ctx := handlers(t), member()
	shipped, err := h.ListAgentTemplates(ctx, api.ListAgentTemplatesRequestObject{})
	apitest.Answer(t, shipped)
	if err != nil {
		t.Fatal(err)
	}
	var last api.AgentTemplate
	for _, item := range shipped.(api.ListAgentTemplates200JSONResponse).Items {
		created, err := h.CreateAgentTemplate(ctx, api.CreateAgentTemplateRequestObject{Body: &api.AgentTemplateCreate{
			Scope: api.AgentTemplateScopeWorkspace, Definition: imported(t, h, item.Id),
		}})
		if err != nil {
			t.Fatalf("%s: %v", item.Id, err)
		}
		apitest.Answer(t, created)
		last = api.AgentTemplate(created.(api.CreateAgentTemplate201JSONResponse))
	}
	list, err := h.ListAgentTemplates(ctx, api.ListAgentTemplatesRequestObject{})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, list)
	update := &api.AgentTemplateUpdate{Version: last.Version, Definition: asFile(t, last.Definition)}
	updated, err := h.UpdateAgentTemplate(ctx, api.UpdateAgentTemplateRequestObject{TemplateId: last.Id, Body: update})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, updated)
	stale, err := h.UpdateAgentTemplate(ctx, api.UpdateAgentTemplateRequestObject{TemplateId: last.Id, Body: update})
	apitest.Answer(t, stale)
	status, _ := Status(err)
	if kind, ok := Type(err); status != http.StatusConflict || !ok || kind != api.ProblemVersionStale {
		t.Errorf("an old version: %v", err)
	}
	gone, err := h.DeleteAgentTemplate(ctx, api.DeleteAgentTemplateRequestObject{TemplateId: last.Id})
	apitest.Answer(t, gone)
	if err != nil {
		t.Errorf("deleting: %v", err)
	}
}

func TestThePolicyOverHTTP(t *testing.T) {
	h := handlers(t)
	refused, err := h.GetAgentTemplatePolicy(member(), api.GetAgentTemplatePolicyRequestObject{})
	apitest.Answer(t, refused)
	if status, ok := Status(err); !ok || status != http.StatusForbidden {
		t.Errorf("a member: %v", err)
	}
	admin := identity.WithPrincipal(context.Background(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin})
	got, err := h.GetAgentTemplatePolicy(admin, api.GetAgentTemplatePolicyRequestObject{})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, got)
	p := got.(api.GetAgentTemplatePolicy200JSONResponse)
	p.Limits.PerPerson = 3
	set, err := h.SetAgentTemplatePolicy(admin, api.SetAgentTemplatePolicyRequestObject{Body: &api.AgentTemplatePolicyChange{
		Version: p.Version, Apply: p.Apply, WritePerson: p.WritePerson, WriteWorkspace: p.WriteWorkspace, Hidden: []string{p.Shipped[0].Id}, Limits: p.Limits,
	}})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, set)
	if now := set.(api.SetAgentTemplatePolicy200JSONResponse); now.Limits.PerPerson != 3 || now.UpdatedBy == nil || len(now.Shipped) != len(p.Shipped) {
		t.Errorf("set %+v", now)
	}
}

// A person's export has each template they wrote.
func TestTheExportHoldsWhatAPersonWrote(t *testing.T) {
	out, err := exportedWritten(templates.Written{ID: uuid.NewV7(), Scope: templates.ScopePerson, Version: 2, Definition: []byte(`{
		"id":"x","version":2,"texts":{"en":{"title":"X","summary":"Y"}},"parts":[]}`)})
	if err != nil || out.Version != 2 || out.Definition.Id != "x" {
		t.Errorf("exported %+v, %v", out, err)
	}
}
