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
	assistants struct {
		kept map[uuid.UUID]assistant.Assistant
	}
	members struct{}
	flows   struct {
		kept map[uuid.UUID]workflows.Workflow
	}
	auditLog struct{}
)

func (a assistants) Assistant(_ context.Context, id uuid.UUID) (assistant.Assistant, error) {
	got, ok := a.kept[id]
	if !ok {
		return assistant.Assistant{}, assistant.ErrNotFound
	}
	return got, nil
}
func (a assistants) Managed(ctx context.Context, id uuid.UUID) (assistant.Assistant, error) {
	return a.Assistant(ctx, id)
}
func (a assistants) Update(ctx context.Context, id uuid.UUID, _ assistant.Change) (assistant.Assistant, error) {
	return a.Assistant(ctx, id)
}
func (assistants) CheckNew(context.Context, assistant.NewAssistant) error { return nil }
func (a assistants) Create(_ context.Context, in assistant.NewAssistant) (assistant.Assistant, error) {
	made := assistant.Assistant{ID: uuid.NewV7(), DisplayName: in.DisplayName}
	made.Provider, made.Model, made.Instructions = in.Provider, in.Model, in.Instructions
	a.kept[made.ID] = made
	return made, nil
}
func (assistants) SetDisabled(context.Context, uuid.UUID, bool) (assistant.Assistant, error) {
	return assistant.Assistant{}, nil
}
func (assistants) Models(context.Context, bool) ([]assistant.ModelOption, error) { return nil, nil }
func (assistants) SkillParts() assistant.SkillParts                              { return nil }

func (members) MayAddMember(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (bool, error) {
	return false, nil
}
func (members) MembersAmong(_ context.Context, _ uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	return ids, nil
}
func (members) AddNewMember(context.Context, uuid.UUID, uuid.UUID) (chat.Member, bool, error) {
	return chat.Member{}, true, nil
}
func (members) TakeBackAdd(context.Context, uuid.UUID, uuid.UUID, time.Time) error { return nil }

func (flows) Validate(context.Context, workflows.Request) (workflows.Validation, error) {
	return workflows.Validation{Payers: []workflows.Payer{{StepID: "summary", Side: workflows.SideChannel, ChannelID: uuid.NewV7()}}}, nil
}
func (flows) MayCreate(_ context.Context, r workflows.Request, _ ...string) (string, error) {
	return r.Name, nil
}
func (f flows) Create(_ context.Context, r workflows.Request) (workflows.Workflow, error) {
	w := workflows.Workflow{ID: uuid.NewV7(), Scope: r.Scope, ChannelID: r.ChannelID, Name: r.Name, Definition: r.Definition, Manageable: true}
	f.kept[w.ID] = w
	return w, nil
}
func (f flows) Get(_ context.Context, id uuid.UUID) (workflows.Workflow, error) {
	return f.kept[id], nil
}
func (f flows) Exists(_ context.Context, id uuid.UUID) (bool, error) {
	_, ok := f.kept[id]
	return ok, nil
}
func (f flows) Update(_ context.Context, id uuid.UUID, ch workflows.Change) (workflows.Workflow, error) {
	w := f.kept[id]
	w.Name, w.Definition = *ch.Name, ch.Definition
	f.kept[id] = w
	return w, nil
}
func (flows) Delete(context.Context, uuid.UUID) error { return nil }

func (auditLog) Record(context.Context, audit.Entry) {}

func standupBody() api.AgentTemplateApplication {
	owner, provider, model := api.AgentTemplateAgentChoiceOwner("me"), "anthropic", "claude-sonnet-5-5"
	return api.AgentTemplateApplication{
		TemplateId: "daily-standup", TemplateVersion: new(1),
		Values: map[string]any{
			"channel": uuid.NewV7().String(), "days": []any{"mon"}, "questionsAt": "09:00", "summaryAt": "11:00",
			"timeZone": "Europe/Vienna", "questions": "What blocks you?",
		},
		Agent: api.AgentTemplateAgentChoice{Owner: &owner, Provider: &provider, Model: &model},
	}
}

// The preview, applying and reading back answer as the contract has
// them, and a retry's read finds what applying created.
func TestPreviewApplyAndReadAnswerAsTheContractSays(t *testing.T) {
	h := handlers(t)
	ctx := member()
	body := standupBody()
	preview, err := h.PreviewAgentTemplate(ctx, api.PreviewAgentTemplateRequestObject{Body: &body})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, preview)
	if p := preview.(api.PreviewAgentTemplate200JSONResponse); !p.Applicable || len(p.Parts) != 3 || p.Parts[2].Workflow == nil {
		t.Fatalf("preview %+v", p)
	}
	applied, err := h.ApplyAgentTemplate(ctx, api.ApplyAgentTemplateRequestObject{Body: &body})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, applied)
	id := applied.(api.ApplyAgentTemplate201JSONResponse).Id
	got, err := h.GetAppliedAgentTemplate(ctx, api.GetAppliedAgentTemplateRequestObject{AppliedId: id})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, got)
	list, err := h.ListAppliedAgentTemplates(ctx, api.ListAppliedAgentTemplatesRequestObject{})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, list)
	if items := list.(api.ListAppliedAgentTemplates200JSONResponse).Items; len(items) != 1 || items[0].Id != id {
		t.Errorf("listed %+v", items)
	}
	removed, err := h.RemoveAppliedAgentTemplate(ctx, api.RemoveAppliedAgentTemplateRequestObject{
		AppliedId: id, Params: api.RemoveAppliedAgentTemplateParams{KeepAgent: new(true)},
	})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, removed)
	r := removed.(api.RemoveAppliedAgentTemplate200JSONResponse)
	if len(r.Parts) != 3 || r.Parts[0].Outcome != api.AppliedAgentTemplateRemovedPartOutcomeKept {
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
	answer, err := handlers(t).ApplyAgentTemplate(member(), api.ApplyAgentTemplateRequestObject{Body: &body})
	apitest.Answer(t, answer)
	if !errors.Is(err, templates.ErrStale) {
		t.Errorf("another version: %v", err)
	}
}
