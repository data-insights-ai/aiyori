// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// The parts' operations, each allowing everything, for the answers'
// form; the applying package tests who may.
type (
	assistants struct{}
	members    struct{}
	flows      struct{}
	auditLog   struct{}
)

func (assistants) Assistant(context.Context, uuid.UUID) (assistant.Assistant, error) {
	return assistant.Assistant{}, assistant.ErrNotFound
}
func (assistants) CheckNew(context.Context, assistant.NewAssistant) error { return nil }
func (assistants) Create(_ context.Context, in assistant.NewAssistant) (assistant.Assistant, error) {
	return assistant.Assistant{ID: uuid.NewV7(), DisplayName: in.DisplayName}, nil
}
func (assistants) SetDisabled(context.Context, uuid.UUID, bool) (assistant.Assistant, error) {
	return assistant.Assistant{}, nil
}
func (assistants) Models(context.Context, bool) ([]assistant.ModelOption, error) { return nil, nil }
func (assistants) SkillParts() assistant.SkillParts                              { return nil }

func (members) MayAddMember(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (bool, error) {
	return false, nil
}
func (members) AddNewMember(context.Context, uuid.UUID, uuid.UUID) (chat.Member, bool, error) {
	return chat.Member{}, true, nil
}
func (members) TakeBackAdd(context.Context, uuid.UUID, uuid.UUID, time.Time) error { return nil }

func (flows) Validate(context.Context, workflows.Request) (workflows.Validation, error) {
	return workflows.Validation{Payers: []workflows.Payer{{StepID: "summary", Side: workflows.SideChannel, ChannelID: uuid.NewV7()}}}, nil
}
func (flows) MayCreate(context.Context, workflows.Request) error { return nil }
func (flows) Create(_ context.Context, r workflows.Request) (workflows.Workflow, error) {
	return workflows.Workflow{ID: uuid.NewV7(), ChannelID: r.ChannelID}, nil
}
func (flows) Delete(context.Context, uuid.UUID) error { return nil }

func (auditLog) Record(context.Context, audit.Entry) {}

func standupBody() api.AssistantTemplateApplication {
	owner, provider, model := api.AssistantTemplateAssistantChoiceOwner("me"), "anthropic", "claude-sonnet-5-5"
	return api.AssistantTemplateApplication{
		TemplateId: "daily-standup", TemplateVersion: new(1),
		Values: map[string]any{
			"channel": uuid.NewV7().String(), "days": []any{"mon"}, "questionsAt": "09:00", "summaryAt": "11:00",
			"timeZone": "Europe/Vienna", "questions": "What blocks you?",
		},
		Assistant: api.AssistantTemplateAssistantChoice{Owner: &owner, Provider: &provider, Model: &model},
	}
}

// The preview, applying and reading back answer as the contract has
// them, and a retry's read finds what applying created.
func TestPreviewApplyAndReadAnswerAsTheContractSays(t *testing.T) {
	h := handlers(t)
	ctx := member()
	body := standupBody()
	preview, err := h.PreviewAssistantTemplate(ctx, api.PreviewAssistantTemplateRequestObject{Body: &body})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, preview)
	if p := preview.(api.PreviewAssistantTemplate200JSONResponse); !p.Applicable || len(p.Parts) != 3 || p.Parts[2].Workflow == nil {
		t.Fatalf("preview %+v", p)
	}
	applied, err := h.ApplyAssistantTemplate(ctx, api.ApplyAssistantTemplateRequestObject{Body: &body})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, applied)
	id := applied.(api.ApplyAssistantTemplate201JSONResponse).Id
	got, err := h.GetAppliedAssistantTemplate(ctx, api.GetAppliedAssistantTemplateRequestObject{AppliedId: id})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, got)
	list, err := h.ListAppliedAssistantTemplates(ctx, api.ListAppliedAssistantTemplatesRequestObject{})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, list)
	if items := list.(api.ListAppliedAssistantTemplates200JSONResponse).Items; len(items) != 1 || items[0].Id != id {
		t.Errorf("listed %+v", items)
	}
	removed, err := h.RemoveAppliedAssistantTemplate(ctx, api.RemoveAppliedAssistantTemplateRequestObject{
		AppliedId: id, Params: api.RemoveAppliedAssistantTemplateParams{KeepAssistant: new(true)},
	})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, removed)
	r := removed.(api.RemoveAppliedAssistantTemplate200JSONResponse)
	if len(r.Parts) != 3 || r.Parts[0].Outcome != api.AppliedAssistantTemplateRemovedPartOutcomeKept {
		t.Errorf("removed %+v", r)
	}
}

// A refused part answers with its operation's status, which its owner
// gives, and a text that names the part; a stale template is 409.
func TestAPartsErrorKeepsItsOperationsStatus(t *testing.T) {
	err := error(&templates.PartError{Index: 2, Kind: "workflow", Err: workflows.ErrForbidden})
	if _, ok := Status(err); ok || !Detail(err) || !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("a part's error: status by templates, detail %v", Detail(err))
	}
	if status, ok := Status(templates.ErrStale); !ok || status != http.StatusConflict {
		t.Errorf("stale %d", status)
	}
	body := standupBody()
	body.TemplateVersion = new(2)
	answer, err := handlers(t).ApplyAssistantTemplate(member(), api.ApplyAssistantTemplateRequestObject{Body: &body})
	apitest.Answer(t, answer)
	if !errors.Is(err, templates.ErrStale) {
		t.Errorf("another version: %v", err)
	}
}
