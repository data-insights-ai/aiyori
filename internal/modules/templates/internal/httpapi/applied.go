// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// PreviewAgentTemplate implements api.TemplatesOperations.
func (h *Handlers) PreviewAgentTemplate(
	ctx context.Context, r api.PreviewAgentTemplateRequestObject,
) (api.PreviewAgentTemplateResponseObject, error) {
	p, err := h.applying.Preview(ctx, request(*r.Body))
	if err != nil {
		return nil, err
	}
	out := api.PreviewAgentTemplate200JSONResponse{
		TemplateId: p.TemplateID, TemplateVersion: p.Version, Applicable: p.Applicable(), Parts: []api.AgentTemplatePreviewPart{},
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

// ApplyAgentTemplate implements api.TemplatesOperations.
func (h *Handlers) ApplyAgentTemplate(
	ctx context.Context, r api.ApplyAgentTemplateRequestObject,
) (api.ApplyAgentTemplateResponseObject, error) {
	a, err := h.applying.Apply(ctx, request(*r.Body))
	if err != nil {
		return nil, err
	}
	out := toApplied(a)
	for i := range out.Parts {
		if addresses := a.Uninvited[out.Parts[i].Part]; len(addresses) > 0 {
			out.Parts[i].Uninvited = &addresses
		}
	}
	return api.ApplyAgentTemplate201JSONResponse(out), nil
}

// InviteAppliedAgentTemplateGuests implements api.TemplatesOperations. A
// row that failed for a reason that is no refusal is logged and answered
// as an internal problem: failing the request would lose the links of the
// guests invited beside it.
func (h *Handlers) InviteAppliedAgentTemplateGuests(
	ctx context.Context, r api.InviteAppliedAgentTemplateGuestsRequestObject,
) (api.InviteAppliedAgentTemplateGuestsResponseObject, error) {
	guests := map[int][]string{}
	for _, c := range r.Body.Channels {
		guests[c.Part] = append(guests[c.Part], c.Addresses...)
	}
	results, err := h.applying.InviteGuests(ctx, uuid.UUID(r.AppliedId), guests)
	if err != nil {
		return nil, err
	}
	items := make([]api.InviteResult, len(results))
	for i, result := range results {
		if items[i], err = h.invites(ctx, result); err != nil {
			h.logger.LogAttrs(ctx, slog.LevelError, "invite an applied template's guest", slog.String("applied_id", r.AppliedId.String()), slog.Any("error", err))
			p := api.ProblemInternal.Problem(ctx, "")
			items[i] = api.InviteResult{Email: result.Email, Problem: &api.InviteProblem{Type: p.Type, Title: p.Title, Status: p.Status, Instance: p.Instance}}
		}
	}
	return api.InviteAppliedAgentTemplateGuests200JSONResponse{Items: items}, nil
}

// ListAppliedAgentTemplates implements api.TemplatesOperations.
func (h *Handlers) ListAppliedAgentTemplates(
	ctx context.Context, r api.ListAppliedAgentTemplatesRequestObject,
) (api.ListAppliedAgentTemplatesResponseObject, error) {
	limit := 0
	if r.Params.Limit != nil {
		limit = *r.Params.Limit
	}
	list, next, err := h.applying.List(ctx, r.Params.Cursor, limit)
	if err != nil {
		return nil, err
	}
	out := api.ListAppliedAgentTemplates200JSONResponse{Items: make([]api.AppliedAgentTemplate, len(list))}
	for i, a := range list {
		out.Items[i] = toApplied(a)
	}
	if next != "" {
		out.NextCursor = &next
	}
	return out, nil
}

// GetAppliedAgentTemplate implements api.TemplatesOperations.
func (h *Handlers) GetAppliedAgentTemplate(
	ctx context.Context, r api.GetAppliedAgentTemplateRequestObject,
) (api.GetAppliedAgentTemplateResponseObject, error) {
	a, err := h.applying.Get(ctx, uuid.UUID(r.AppliedId))
	if err != nil {
		return nil, err
	}
	return api.GetAppliedAgentTemplate200JSONResponse(toApplied(a)), nil
}

// RemoveAppliedAgentTemplate implements api.TemplatesOperations.
func (h *Handlers) RemoveAppliedAgentTemplate(
	ctx context.Context, r api.RemoveAppliedAgentTemplateRequestObject,
) (api.RemoveAppliedAgentTemplateResponseObject, error) {
	parts, err := h.applying.Remove(ctx, uuid.UUID(r.AppliedId), applying.Removal{
		KeepAssistant:   r.Params.KeepAgent != nil && *r.Params.KeepAgent,
		ArchiveChannels: r.Params.ArchiveChannels != nil && *r.Params.ArchiveChannels,
	})
	if err != nil {
		return nil, err
	}
	out := api.AppliedAgentTemplateRemoval{AppliedId: r.AppliedId, Parts: make([]api.AppliedAgentTemplateRemovedPart, len(parts))}
	for i, p := range parts {
		out.Parts[i] = api.AppliedAgentTemplateRemovedPart{
			Part: p.Index, Kind: api.AgentTemplatePartKind(p.Kind), Id: types.UUID(p.ID),
			Outcome: api.AppliedAgentTemplateRemovedPartOutcome(p.Outcome),
		}
	}
	return api.RemoveAppliedAgentTemplate200JSONResponse(out), nil
}

// request is the service's request of the contract's.
func request(b api.AgentTemplateApplication) applying.Request {
	r := applying.Request{TemplateID: b.TemplateId, Values: b.Values, SkillDigests: map[int]string{}}
	if b.TemplateVersion != nil {
		r.Version = *b.TemplateVersion
	}
	if b.Values == nil {
		r.Values = map[string]any{}
	}
	c := b.Agent
	if c.AgentId != nil {
		r.Assistant.ID = uuid.UUID(*c.AgentId)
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

func toPreviewPart(p applying.PartPreview) (api.AgentTemplatePreviewPart, error) {
	out := api.AgentTemplatePreviewPart{Part: p.Index, Kind: api.AgentTemplatePartKind(p.Kind)}
	if c := p.Channel; c != nil {
		out.Channel = &api.AgentTemplatePreviewChannel{
			Name: c.Name, Kind: api.AgentTemplatePreviewChannelKind(c.Kind), Topic: c.Topic, Labels: c.Labels,
			Members: toIDs(c.Members), Guests: c.Guests, Invites: c.Invites,
		}
	}
	if a := p.Assistant; a != nil {
		out.Agent = &api.AgentTemplatePreviewAgent{
			AgentId: optionalID(a.ID), DisplayName: a.DisplayName, Instructions: a.Instructions, KeepsInstructions: a.Keeps,
			Provider: a.Provider, Model: a.Model, Keyed: a.Keyed,
		}
	}
	out.ChannelId, out.ChannelPart = optionalID(p.ChannelID), p.ChannelPart
	if p.Kind == "membership" {
		out.AlreadyMember = new(p.AlreadyMember)
	}
	if wf := p.Workflow; wf != nil {
		var def api.WorkflowDefinition
		if err := json.Unmarshal(wf.Definition, &def); err != nil {
			return out, fmt.Errorf("templates/httpapi: a workflow part's definition: %w", err)
		}
		out.Workflow = &api.AgentTemplatePreviewWorkflow{
			Name: wf.Name, Scope: api.AgentTemplatePreviewWorkflowScope(wf.Scope), Enabled: wf.Enabled, Definition: def, Payers: toPayers(wf.Payers),
		}
	}
	if sk := p.Skill; sk != nil {
		files := make([]api.AgentTemplateFile, len(sk.Files))
		for i, f := range sk.Files {
			files[i] = api.AgentTemplateFile{Path: f.Path, Content: f.Content}
		}
		out.Skill = &api.AgentTemplatePreviewSkill{Files: files, Digest: sk.Digest, Approves: sk.Approves}
	}
	contentPreview(p, &out)
	if r := p.Refusal; r != nil {
		out.Refusal = &api.AgentTemplateRefusal{Code: api.AgentTemplateRefusalCode(r.Code), Message: r.Message()}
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

// contentPreview puts a data set or a document part's preview into out.
func contentPreview(p applying.PartPreview, out *api.AgentTemplatePreviewPart) {
	if d := p.DataSet; d != nil {
		columns := make([]api.DataSetColumn, len(d.Columns))
		for i, c := range d.Columns {
			columns[i] = api.DataSetColumn{Name: c.Name, Type: api.DataSetColumnType(c.Type)}
		}
		out.DataSet = &api.AgentTemplatePreviewDataSet{Name: d.Name, Columns: columns, KeyColumn: optionalText(d.Key), Audience: api.DataSetAudience(d.Audience)}
	}
	if d := p.Document; d != nil {
		out.Document = &api.AgentTemplatePreviewDocument{Title: optionalText(d.Title), Markdown: d.Markdown, Writes: d.Writes}
		if d.Section != "" {
			out.Document.Section = new(api.AgentTemplateDocumentSection(d.Section))
		}
	}
}

func optionalText(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func toPayers(payers []workflows.Payer) []api.WorkflowPayer {
	out := make([]api.WorkflowPayer, len(payers))
	for i, p := range payers {
		out[i] = api.WorkflowPayer{StepId: p.StepID, Side: api.WorkflowPayerSide(p.Side), ChannelId: optionalID(p.ChannelID), LabelId: optionalID(p.LabelID)}
	}
	return out
}

func toApplied(a applying.Applied) api.AppliedAgentTemplate {
	return api.AppliedAgentTemplate{
		Id: types.UUID(a.ID), TemplateId: a.TemplateID, Source: api.AgentTemplateSource(a.Source), TemplateVersion: a.Version,
		Values: a.Values, AppliedBy: optionalID(a.AppliedBy), OwnerId: optionalID(a.OwnerID), AppliedAt: a.AppliedAt, Parts: toParts(a.Parts),
	}
}

func toParts(parts []applying.AppliedPart) []api.AppliedAgentTemplatePart {
	out := make([]api.AppliedAgentTemplatePart, len(parts))
	for i, p := range parts {
		out[i] = api.AppliedAgentTemplatePart{Part: p.Index, Kind: api.AgentTemplatePartKind(p.Kind), Id: types.UUID(p.ID), Created: p.Created}
		if p.Kind == "skill" {
			out[i].Approved = new(p.Approved)
		}
		if len(p.Invitations) > 0 {
			out[i].InvitationIds = new(toIDs(p.Invitations))
		}
	}
	return out
}

// toProblems are problems as the contract carries them, each code in the
// list the contract has it in.
func toProblems(problems []templates.Problem) ([]api.AgentTemplateProblem, error) {
	out := make([]api.AgentTemplateProblem, len(problems))
	for i, p := range problems {
		out[i] = api.AgentTemplateProblem{Path: p.Path, Message: p.Message}
		var err error
		if api.AgentTemplateProblemCode(p.Code).Valid() {
			err = out[i].Code.FromAgentTemplateProblemCode(api.AgentTemplateProblemCode(p.Code))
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

func toIDs(ids []uuid.UUID) []types.UUID {
	out := make([]types.UUID, len(ids))
	for i, id := range ids {
		out[i] = types.UUID(id)
	}
	return out
}

func optionalID(id uuid.UUID) *types.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	return new(types.UUID(id))
}
