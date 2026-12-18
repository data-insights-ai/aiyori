// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/definitions"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/templatestest"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

type skills struct{}

func (skills) CheckSkill(map[string][]byte) error { return nil }

func handlers(t *testing.T) *Handlers {
	t.Helper()
	s, err := templates.NewService(templates.Ports{
		Workflows: workflows.NewService(workflows.Ports{Store: &workflowstest.Store{}}), Skills: skills{}, Shipped: definitions.FS,
	})
	if err != nil {
		t.Fatal(err)
	}
	return NewHandlers(s, applying.NewService(applying.Ports{
		Templates: s, Assistants: assistants{}, Channels: members{}, Workflows: flows{}, Store: &templatestest.Store{}, Audit: auditLog{},
	}))
}

// validate checks definition and its answer against the contract.
func validate(t *testing.T, h *Handlers, definition map[string]any) (api.ValidateAssistantTemplateResponseObject, error) {
	t.Helper()
	body := &api.AssistantTemplateValidationRequest{Definition: definition}
	answer, err := h.ValidateAssistantTemplate(member(), api.ValidateAssistantTemplateRequestObject{Body: body})
	apitest.Answer(t, answer)
	return answer, err
}

func member() context.Context {
	return identity.WithPrincipal(context.Background(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleMember})
}

// The shipped templates are listed with their texts and read with their
// definition, as the contract's schema has it, which validates again.
func TestTheShippedTemplatesAreListedReadAndValid(t *testing.T) {
	h := handlers(t)
	list, err := h.ListAssistantTemplates(member(), api.ListAssistantTemplatesRequestObject{})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, list)
	items := list.(api.ListAssistantTemplates200JSONResponse).Items
	if len(items) == 0 || items[0].Texts.De == nil || items[0].Source != api.AssistantTemplateSourceShipped {
		t.Fatalf("listed %+v", items)
	}
	got, err := h.GetAssistantTemplate(member(), api.GetAssistantTemplateRequestObject{TemplateId: items[0].Id})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, got)
	def := got.(api.GetAssistantTemplate200JSONResponse).Definition
	raw, err := json.Marshal(def)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	checked, err := validate(t, h, body)
	if err != nil {
		t.Fatal(err)
	}
	if v := checked.(api.ValidateAssistantTemplate200JSONResponse); !v.Valid {
		t.Errorf("the definition as read: %+v", v.Problems)
	}
}

// A problem carries its path below the request, its code and params: a
// template's own code for its own fields, a workflow's for a value.
func TestAProblemIsAtItsPathInTheRequest(t *testing.T) {
	h := handlers(t)
	body := map[string]any{"id": "x", "version": 1.0, "texts": map[string]any{}, "parts": []any{}, "color": "red"}
	checked, err := validate(t, h, body)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, p := range checked.(api.ValidateAssistantTemplate200JSONResponse).Problems {
		code, _ := p.Code.AsAssistantTemplateProblemCode()
		got[p.Path] = string(code)
		if p.Path == "/definition/texts" && (p.Params == nil || (*p.Params)["languages"] != "en, de, es") {
			t.Errorf("languages %+v", p.Params)
		}
	}
	if got["/definition/color"] != string(api.WorkflowProblemCodeUnknownField) || got["/definition/texts"] != string(api.AssistantTemplateProblemCodeLanguages) {
		t.Errorf("problems %v", got)
	}
}

// A template's own codes are the contract's, and no workflow's: a code
// is one of the two lists, never both.
func TestEveryCodeIsTheContracts(t *testing.T) {
	for _, c := range definition.Codes() {
		if !api.AssistantTemplateProblemCode(c).Valid() || api.WorkflowProblemCode(c).Valid() {
			t.Errorf("%s is not only in AssistantTemplateProblemCode", c)
		}
	}
}

func TestAnUnknownTemplateIsNotFound(t *testing.T) {
	answer, err := handlers(t).GetAssistantTemplate(member(), api.GetAssistantTemplateRequestObject{TemplateId: "nothing"})
	apitest.Answer(t, answer)
	if status, ok := Status(err); !errors.Is(err, templates.ErrNotFound) || !ok || status != http.StatusNotFound {
		t.Errorf("got %v", err)
	}
}
