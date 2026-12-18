// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// PreviewAssistantTemplate implements api.TemplatesOperations.
func (h *Handlers) PreviewAssistantTemplate(
	ctx context.Context, r api.PreviewAssistantTemplateRequestObject,
) (api.PreviewAssistantTemplateResponseObject, error) {
	p, err := h.applying.Preview(ctx, request(*r.Body))
	if err != nil {
		return nil, err
	}
	out := api.PreviewAssistantTemplate200JSONResponse{
		TemplateId: p.TemplateID, TemplateVersion: p.Version, Applicable: p.Applicable(), Parts: []api.AssistantTemplatePreviewPart{},
	}
	if out.Problems, err = toProblems(p.Problems); err != nil {
		return nil, err
	}
	for _, part := range p.Parts {
		item, err := toPreviewPart(part)
		if err != nil {
			return nil, err
		}
		out.Parts = append(out.Parts, item)
	}
	return out, nil
}

// ApplyAssistantTemplate implements api.TemplatesOperations.
func (h *Handlers) ApplyAssistantTemplate(
	ctx context.Context, r api.ApplyAssistantTemplateRequestObject,
) (api.ApplyAssistantTemplateResponseObject, error) {
	a, err := h.applying.Apply(ctx, request(*r.Body))
	if err != nil {
		return nil, err
	}
	return api.ApplyAssistantTemplate201JSONResponse(toApplied(a)), nil
}

// ListAppliedAssistantTemplates implements api.TemplatesOperations.
func (h *Handlers) ListAppliedAssistantTemplates(
	ctx context.Context, r api.ListAppliedAssistantTemplatesRequestObject,
) (api.ListAppliedAssistantTemplatesResponseObject, error) {
	limit := 0
	if r.Params.Limit != nil {
		limit = *r.Params.Limit
	}
	list, next, err := h.applying.List(ctx, r.Params.Cursor, limit)
	if err != nil {
		return nil, err
	}
	out := api.ListAppliedAssistantTemplates200JSONResponse{Items: make([]api.AppliedAssistantTemplate, len(list))}
	for i, a := range list {
		out.Items[i] = toApplied(a)
	}
	if next != "" {
		out.NextCursor = &next
	}
	return out, nil
}

// GetAppliedAssistantTemplate implements api.TemplatesOperations.
func (h *Handlers) GetAppliedAssistantTemplate(
	ctx context.Context, r api.GetAppliedAssistantTemplateRequestObject,
) (api.GetAppliedAssistantTemplateResponseObject, error) {
	a, err := h.applying.Get(ctx, uuid.UUID(r.AppliedId))
	if err != nil {
		return nil, err
	}
	return api.GetAppliedAssistantTemplate200JSONResponse(toApplied(a)), nil
}

// RemoveAppliedAssistantTemplate implements api.TemplatesOperations.
func (h *Handlers) RemoveAppliedAssistantTemplate(
	ctx context.Context, r api.RemoveAppliedAssistantTemplateRequestObject,
) (api.RemoveAppliedAssistantTemplateResponseObject, error) {
	keep := r.Params.KeepAssistant != nil && *r.Params.KeepAssistant
	parts, err := h.applying.Remove(ctx, uuid.UUID(r.AppliedId), keep)
	if err != nil {
		return nil, err
	}
	out := api.AppliedAssistantTemplateRemoval{AppliedId: r.AppliedId, Parts: make([]api.AppliedAssistantTemplateRemovedPart, len(parts))}
	for i, p := range parts {
		out.Parts[i] = api.AppliedAssistantTemplateRemovedPart{
			Part: p.Index, Kind: api.AssistantTemplatePartKind(p.Kind), Id: types.UUID(p.ID),
			Outcome: api.AppliedAssistantTemplateRemovedPartOutcome(p.Outcome),
		}
	}
	return api.RemoveAppliedAssistantTemplate200JSONResponse(out), nil
}

// request is the service's request of the contract's.
func request(b api.AssistantTemplateApplication) applying.Request {
	r := applying.Request{TemplateID: b.TemplateId, Values: b.Values, SkillDigests: map[int]string{}}
	if b.TemplateVersion != nil {
		r.Version = *b.TemplateVersion
	}
	if b.Values == nil {
		r.Values = map[string]any{}
	}
	c := b.Assistant
	if c.AssistantId != nil {
		r.Assistant.ID = uuid.UUID(*c.AssistantId)
	}
	if c.Owner != nil {
		r.Assistant.Owner = assistant.Owner(*c.Owner)
	}
	if c.Provider != nil {
		r.Assistant.Provider = *c.Provider
	}
	if c.Model != nil {
		r.Assistant.Model = *c.Model
	}
	if b.SkillDigests != nil {
		for _, d := range *b.SkillDigests {
			r.SkillDigests[d.Part] = d.Digest
		}
	}
	return r
}

func toPreviewPart(p applying.PartPreview) (api.AssistantTemplatePreviewPart, error) {
	out := api.AssistantTemplatePreviewPart{Part: p.Index, Kind: api.AssistantTemplatePartKind(p.Kind)}
	if a := p.Assistant; a != nil {
		out.Assistant = &api.AssistantTemplatePreviewAssistant{
			AssistantId: optionalID(a.ID), DisplayName: a.DisplayName, Instructions: a.Instructions, KeepsInstructions: a.Keeps,
			Provider: a.Provider, Model: a.Model, Keyed: a.Keyed,
		}
	}
	if p.Kind == "membership" || p.Kind == "workflow" {
		out.ChannelId = optionalID(p.ChannelID)
	}
	if p.Kind == "membership" {
		out.AlreadyMember = new(p.AlreadyMember)
	}
	if wf := p.Workflow; wf != nil {
		var def api.WorkflowDefinition
		if err := json.Unmarshal(wf.Definition, &def); err != nil {
			return out, fmt.Errorf("templates/httpapi: a workflow part's definition: %w", err)
		}
		out.Workflow = &api.AssistantTemplatePreviewWorkflow{Name: wf.Name, Definition: def, Payers: toPayers(wf.Payers)}
	}
	if sk := p.Skill; sk != nil {
		files := make([]api.AssistantTemplateFile, len(sk.Files))
		for i, f := range sk.Files {
			files[i] = api.AssistantTemplateFile{Path: f.Path, Content: f.Content}
		}
		out.Skill = &api.AssistantTemplatePreviewSkill{Files: files, Digest: sk.Digest, Approves: sk.Approves}
	}
	if r := p.Refusal; r != nil {
		out.Refusal = &api.AssistantTemplateRefusal{Code: api.AssistantTemplateRefusalCode(r.Code), Message: r.Message()}
		if len(r.Problems) > 0 {
			problems, err := toProblems(r.Problems)
			if err != nil {
				return out, err
			}
			out.Refusal.Problems = &problems
		}
	}
	return out, nil
}

func toPayers(payers []workflows.Payer) []api.WorkflowPayer {
	out := make([]api.WorkflowPayer, len(payers))
	for i, p := range payers {
		out[i] = api.WorkflowPayer{StepId: p.StepID, Side: api.WorkflowPayerSide(p.Side), ChannelId: optionalID(p.ChannelID), LabelId: optionalID(p.LabelID)}
	}
	return out
}

func toApplied(a applying.Applied) api.AppliedAssistantTemplate {
	return api.AppliedAssistantTemplate{
		Id: types.UUID(a.ID), TemplateId: a.TemplateID, Source: api.AssistantTemplateSource(a.Source), TemplateVersion: a.Version,
		Values: a.Values, AppliedBy: optionalID(a.AppliedBy), OwnerId: optionalID(a.OwnerID), AppliedAt: a.AppliedAt, Parts: toParts(a.Parts),
	}
}

func toParts(parts []applying.AppliedPart) []api.AppliedAssistantTemplatePart {
	out := make([]api.AppliedAssistantTemplatePart, len(parts))
	for i, p := range parts {
		out[i] = api.AppliedAssistantTemplatePart{Part: p.Index, Kind: api.AssistantTemplatePartKind(p.Kind), Id: types.UUID(p.ID), Created: p.Created}
		if p.Kind == "skill" {
			out[i].Approved = new(p.Approved)
		}
	}
	return out
}

// toProblems are problems as the contract carries them, each code in the
// list the contract has it in.
func toProblems(problems []templates.Problem) ([]api.AssistantTemplateProblem, error) {
	out := make([]api.AssistantTemplateProblem, len(problems))
	for i, p := range problems {
		out[i] = api.AssistantTemplateProblem{Path: p.Path, Message: p.Message}
		var err error
		if api.AssistantTemplateProblemCode(p.Code).Valid() {
			err = out[i].Code.FromAssistantTemplateProblemCode(api.AssistantTemplateProblemCode(p.Code))
		} else {
			err = out[i].Code.FromWorkflowProblemCode(api.WorkflowProblemCode(p.Code))
		}
		if err != nil {
			return nil, fmt.Errorf("templates/httpapi: a problem's code: %w", err)
		}
		if len(p.Params) > 0 {
			out[i].Params = &p.Params
		}
	}
	return out, nil
}

func optionalID(id uuid.UUID) *types.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	return new(types.UUID(id))
}
