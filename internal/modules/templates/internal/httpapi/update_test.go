// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"testing"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/definitions"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// The preview of an update and the update answer as the contract has
// them: a workflow someone renamed is edited, with what it says now, and
// written once overwrite names it.
func TestAnUpdateAnswersAsTheContractSays(t *testing.T) {
	kept := flows{kept: map[uuid.UUID]workflows.Workflow{}}
	h := handlersOn(t, definitions.FS, kept)
	ctx, body := member(), standupBody()
	applied, err := h.ApplyAgentTemplate(ctx, api.ApplyAgentTemplateRequestObject{Body: &body})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, applied)
	id := applied.(api.ApplyAgentTemplate201JSONResponse).Id
	flow := uuid.UUID(applied.(api.ApplyAgentTemplate201JSONResponse).Parts[2].Id)
	renamed := kept.kept[flow]
	renamed.Name = "Ours"
	kept.kept[flow] = renamed
	r := api.AppliedAgentTemplateUpdate{TemplateVersion: new(1), Overwrite: &[]types.UUID{types.UUID(flow)}}
	preview, err := h.PreviewAppliedAgentTemplateUpdate(ctx, api.PreviewAppliedAgentTemplateUpdateRequestObject{AppliedId: id, Body: &r})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, preview)
	p := preview.(api.PreviewAppliedAgentTemplateUpdate200JSONResponse)
	if len(p.Parts) != 3 || p.FromVersion != 1 || p.AppliedId != id {
		t.Fatalf("preview %+v", p)
	}
	if got := p.Parts[2]; got.State != api.AppliedAgentTemplateUpdateStateEdited || !got.Writes || *got.Now.Name != "Ours" || got.Now.Definition == nil {
		t.Errorf("the workflow %+v", got)
	}
	updated, err := h.UpdateAppliedAgentTemplate(ctx, api.UpdateAppliedAgentTemplateRequestObject{AppliedId: id, Body: &r})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, updated)
	if kept.kept[flow].Name == "Ours" {
		t.Error("the workflow was not written")
	}
}

// What a part says now has only the fields of its kind.
func TestAPartsContentHasItsFields(t *testing.T) {
	c, err := toContent(applying.Content{
		Name: "Figures", Columns: []datasets.Column{{Name: "value", Type: "number"}}, Files: []applying.File{{Path: "SKILL.md", Content: "Greet."}},
	})
	if err != nil || *c.Name != "Figures" || (*c.Columns)[0].Name != "value" || (*c.Files)[0].Content != "Greet." || c.Definition != nil || c.Title != nil {
		t.Errorf("content %+v, %v", c, err)
	}
}
