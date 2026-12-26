// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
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
	return handlersOf(t, definitions.FS)
}

// handlersOf answer with shipped's templates.
func handlersOf(t *testing.T, shipped fs.FS) *Handlers {
	t.Helper()
	return handlersOn(t, shipped, flows{kept: map[uuid.UUID]workflows.Workflow{}})
}

// handlersOn are handlersOf whose workflows are kept.
func handlersOn(t *testing.T, shipped fs.FS, kept flows) *Handlers {
	t.Helper()
	s, err := templates.NewService(templates.Ports{
		Owners:  templatestest.Owners(t, workflows.NewService(workflows.Ports{Store: &workflowstest.Store{}}), skills{}),
		Shipped: shipped, Store: &templatestest.Store{}, Audit: templatestest.Audit{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return NewHandlers(s, applying.NewService(applying.Ports{
		Templates: s, Assistants: assistants{kept: map[uuid.UUID]assistant.Assistant{}}, Chat: members{},
		Channels: members{}, NewChannels: members{}, Labels: customerLabel{},
		Invitations: guestList{}, Workflows: kept, DataSets: sets{}, Documents: papers{},
		Store: &templatestest.Store{}, Audit: auditLog{}, Logger: slog.New(slog.DiscardHandler),
	}), nil, inviteResult, slog.New(slog.DiscardHandler))
}

// validate checks definition and its answer against the contract.
func validate(t *testing.T, h *Handlers, definition map[string]any) (api.ValidateAgentTemplateResponseObject, error) {
	t.Helper()
	body := &api.AgentTemplateValidationRequest{Definition: definition}
	answer, err := h.ValidateAgentTemplate(member(), api.ValidateAgentTemplateRequestObject{Body: body})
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
	list, err := h.ListAgentTemplates(member(), api.ListAgentTemplatesRequestObject{})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, list)
	items := list.(api.ListAgentTemplates200JSONResponse).Items
	if len(items) == 0 || items[0].Texts.De == nil || items[0].Source != api.AgentTemplateSourceShipped {
		t.Fatalf("listed %+v", items)
	}
	got, err := h.GetAgentTemplate(member(), api.GetAgentTemplateRequestObject{TemplateId: items[0].Id})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, got)
	def := got.(api.GetAgentTemplate200JSONResponse).Definition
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
	if v := checked.(api.ValidateAgentTemplate200JSONResponse); !v.Valid {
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
	for _, p := range checked.(api.ValidateAgentTemplate200JSONResponse).Problems {
		code, _ := p.Code.AsAgentTemplateProblemCode()
		got[p.Path] = string(code)
		if p.Path == "/definition/texts" && (p.Params == nil || (*p.Params)["languages"] != "en, de, es") {
			t.Errorf("languages %+v", p.Params)
		}
	}
	if got["/definition/color"] != string(api.WorkflowProblemCodeUnknownField) || got["/definition/texts"] != string(api.AgentTemplateProblemCodeLanguages) {
		t.Errorf("problems %v", got)
	}
}

// A template's own codes are the contract's, and no workflow's: a code
// is one of the two lists, never both.
func TestEveryCodeIsTheContracts(t *testing.T) {
	for _, c := range definition.Codes() {
		if !api.AgentTemplateProblemCode(c).Valid() || api.WorkflowProblemCode(c).Valid() {
			t.Errorf("%s is not only in AssistantTemplateProblemCode", c)
		}
	}
}

func TestAnUnknownTemplateIsNotFound(t *testing.T) {
	answer, err := handlers(t).GetAgentTemplate(member(), api.GetAgentTemplateRequestObject{TemplateId: "nothing"})
	apitest.Answer(t, answer)
	if status, ok := Status(err); !errors.Is(err, templates.ErrNotFound) || !ok || status != http.StatusNotFound {
		t.Errorf("got %v", err)
	}
}
