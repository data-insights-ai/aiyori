// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

// The gallery: the templates, what a member writes and drafts, and the
// policy.

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/drafting"
)

// ListAgentTemplates implements api.TemplatesOperations.
func (h *Handlers) ListAgentTemplates(ctx context.Context, r api.ListAgentTemplatesRequestObject) (api.ListAgentTemplatesResponseObject, error) {
	limit := 0
	if r.Params.Limit != nil {
		limit = *r.Params.Limit
	}
	list, viewer, next, err := h.service.List(ctx, r.Params.Cursor, limit)
	if err != nil {
		return nil, err
	}
	out := api.ListAgentTemplates200JSONResponse{Items: toSummaries(list), Viewer: &api.AgentTemplateViewer{
		MayApply: viewer.MayApply, MayWritePerson: viewer.MayWritePerson, MayWriteWorkspace: viewer.MayWriteWorkspace,
	}}
	if next != "" {
		out.NextCursor = &next
	}
	return out, nil
}

// GetAgentTemplate implements api.TemplatesOperations.
func (h *Handlers) GetAgentTemplate(ctx context.Context, r api.GetAgentTemplateRequestObject) (api.GetAgentTemplateResponseObject, error) {
	t, err := h.service.Get(ctx, r.TemplateId)
	if err != nil {
		return nil, err
	}
	out, err := toTemplate(t)
	return api.GetAgentTemplate200JSONResponse(out), err
}

// CreateAgentTemplate implements api.TemplatesOperations.
func (h *Handlers) CreateAgentTemplate(ctx context.Context, r api.CreateAgentTemplateRequestObject) (api.CreateAgentTemplateResponseObject, error) {
	raw, err := json.Marshal(r.Body.Definition)
	if err != nil {
		return nil, fmt.Errorf("templates/httpapi: the definition: %w", err)
	}
	t, err := h.service.Create(ctx, templates.Scope(r.Body.Scope), raw)
	if err != nil {
		return nil, err
	}
	out, err := toTemplate(t)
	return api.CreateAgentTemplate201JSONResponse(out), err
}

// UpdateAgentTemplate implements api.TemplatesOperations.
func (h *Handlers) UpdateAgentTemplate(ctx context.Context, r api.UpdateAgentTemplateRequestObject) (api.UpdateAgentTemplateResponseObject, error) {
	raw, err := json.Marshal(r.Body.Definition)
	if err != nil {
		return nil, fmt.Errorf("templates/httpapi: the definition: %w", err)
	}
	var scope templates.Scope
	if r.Body.Scope != nil {
		scope = templates.Scope(*r.Body.Scope)
	}
	t, err := h.service.Update(ctx, r.TemplateId, r.Body.Version, scope, raw)
	if err != nil {
		return nil, err
	}
	out, err := toTemplate(t)
	return api.UpdateAgentTemplate200JSONResponse(out), err
}

// DeleteAgentTemplate implements api.TemplatesOperations.
func (h *Handlers) DeleteAgentTemplate(ctx context.Context, r api.DeleteAgentTemplateRequestObject) (api.DeleteAgentTemplateResponseObject, error) {
	if err := h.service.Delete(ctx, r.TemplateId); err != nil {
		return nil, err
	}
	return api.DeleteAgentTemplate204Response{}, nil
}

// DraftAgentTemplate implements api.TemplatesOperations.
func (h *Handlers) DraftAgentTemplate(ctx context.Context, r api.DraftAgentTemplateRequestObject) (api.DraftAgentTemplateResponseObject, error) {
	in := drafting.Request{
		AssistantID: uuid.UUID(r.Body.AgentId), Language: "en",
		Workflows: idsOf(r.Body.WorkflowIds), Skills: idsOf(r.Body.SkillIds), Documents: idsOf(r.Body.DocumentIds),
	}
	if r.Body.Language != nil {
		in.Language = string(*r.Body.Language)
	}
	raw, err := h.drafting.Draft(ctx, in)
	if err != nil {
		return nil, err
	}
	def, err := toDefinition("a draft", raw)
	return api.DraftAgentTemplate200JSONResponse{Definition: def}, err
}

func idsOf(ids *[]types.UUID) []uuid.UUID {
	if ids == nil {
		return nil
	}
	out := make([]uuid.UUID, len(*ids))
	for i, id := range *ids {
		out[i] = uuid.UUID(id)
	}
	return out
}

// GetAgentTemplatePolicy implements api.TemplatesOperations.
func (h *Handlers) GetAgentTemplatePolicy(
	ctx context.Context, _ api.GetAgentTemplatePolicyRequestObject,
) (api.GetAgentTemplatePolicyResponseObject, error) {
	p, shipped, err := h.service.Policy(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetAgentTemplatePolicy200JSONResponse(toPolicy(p, shipped)), nil
}

// SetAgentTemplatePolicy implements api.TemplatesOperations.
func (h *Handlers) SetAgentTemplatePolicy(
	ctx context.Context, r api.SetAgentTemplatePolicyRequestObject,
) (api.SetAgentTemplatePolicyResponseObject, error) {
	l := r.Body.Limits
	p, shipped, err := h.service.SetPolicy(ctx, templates.Policy{
		Version: r.Body.Version, Apply: templates.Who(r.Body.Apply), WritePerson: templates.Who(r.Body.WritePerson),
		WriteWorkspace: templates.Who(r.Body.WriteWorkspace), Hidden: r.Body.Hidden,
		Limits: templates.Limits{
			PerPerson: l.PerPerson, Workspace: l.Workspace, DefinitionBytes: l.DefinitionBytes, Parts: l.Parts, Channels: l.Channels,
		},
	})
	if err != nil {
		return nil, err
	}
	return api.SetAgentTemplatePolicy200JSONResponse(toPolicy(p, shipped)), nil
}

func toPolicy(p templates.Policy, shipped []templates.Template) api.AgentTemplatePolicy {
	limits := func(l templates.Limits) api.AgentTemplateLimits {
		return api.AgentTemplateLimits{
			PerPerson: l.PerPerson, Workspace: l.Workspace, DefinitionBytes: l.DefinitionBytes, Parts: l.Parts, Channels: l.Channels,
		}
	}
	out := api.AgentTemplatePolicy{
		Version: p.Version, Apply: api.AgentTemplateWriters(p.Apply), WritePerson: api.AgentTemplateWriters(p.WritePerson),
		WriteWorkspace: api.AgentTemplateWriters(p.WriteWorkspace), Hidden: append([]string{}, p.Hidden...), Limits: limits(p.Limits),
		Ceilings: limits(templates.Ceilings), Shipped: toSummaries(shipped),
	}
	if p.UpdatedBy != (uuid.UUID{}) {
		out.UpdatedBy = new(types.UUID(p.UpdatedBy))
	}
	if !p.UpdatedAt.IsZero() {
		out.UpdatedAt = &p.UpdatedAt
	}
	return out
}

func toSummaries(list []templates.Template) []api.AgentTemplateSummary {
	out := make([]api.AgentTemplateSummary, len(list))
	for i, t := range list {
		out[i] = api.AgentTemplateSummary{Id: t.ID, Version: t.Version, Source: api.AgentTemplateSource(t.Source), Texts: toTexts(t.Texts)}
		out[i].Scope, out[i].AuthorId, out[i].Manageable = writtenFields(t)
	}
	return out
}

func toTemplate(t templates.Template) (api.AgentTemplate, error) {
	def, err := toDefinition(t.ID, t.Definition)
	if err != nil {
		return api.AgentTemplate{}, err
	}
	out := api.AgentTemplate{Id: t.ID, Version: t.Version, Source: api.AgentTemplateSource(t.Source), Definition: def}
	out.Scope, out.AuthorId, out.Manageable = writtenFields(t)
	if t.Source == templates.SourceWritten {
		out.UpdatedAt = &t.UpdatedAt
	}
	return out, nil
}

// writtenFields are the fields only a written template has.
func writtenFields(t templates.Template) (scope *api.AgentTemplateScope, author *types.UUID, manageable *bool) {
	if t.Source != templates.SourceWritten {
		return nil, nil, nil
	}
	if t.AuthorID != (uuid.UUID{}) {
		author = new(types.UUID(t.AuthorID))
	}
	return new(api.AgentTemplateScope(t.Scope)), author, new(t.Manageable)
}

// toDefinition is raw as the contract has a definition, of name.
func toDefinition(name string, raw []byte) (api.AgentTemplateDefinition, error) {
	var def api.AgentTemplateDefinition
	if err := json.Unmarshal(raw, &def); err != nil {
		return def, fmt.Errorf("templates/httpapi: the definition of %s: %w", name, err)
	}
	return def, nil
}
