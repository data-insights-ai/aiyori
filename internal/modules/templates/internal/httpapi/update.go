// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
)

// PreviewAppliedAgentTemplateUpdate implements api.TemplatesOperations.
func (h *Handlers) PreviewAppliedAgentTemplateUpdate(
	ctx context.Context, r api.PreviewAppliedAgentTemplateUpdateRequestObject,
) (api.PreviewAppliedAgentTemplateUpdateResponseObject, error) {
	p, err := h.applying.PreviewUpdate(ctx, uuid.UUID(r.AppliedId), updateRequest(*r.Body))
	if err != nil {
		return nil, err
	}
	out := api.PreviewAppliedAgentTemplateUpdate200JSONResponse{
		AppliedId: r.AppliedId, TemplateId: p.Applied.TemplateID, FromVersion: p.Applied.Version, TemplateVersion: p.Version,
		Applicable: p.Applicable(), Parts: make([]api.AppliedAgentTemplateUpdatePart, len(p.Parts)),
	}
	if out.Problems, err = toProblems(p.Problems); err != nil {
		return nil, err
	}
	for i, part := range p.Parts {
		item := api.AppliedAgentTemplateUpdatePart{Id: optionalID(part.ID), State: api.AppliedAgentTemplateUpdateState(part.State), Writes: part.Writes}
		if item.After, err = toPreviewPart(part.PartPreview); err != nil {
			return nil, err
		}
		if part.Now != nil {
			if item.Now, err = toContent(*part.Now); err != nil {
				return nil, err
			}
		}
		out.Parts[i] = item
	}
	return out, nil
}

// UpdateAppliedAgentTemplate implements api.TemplatesOperations.
func (h *Handlers) UpdateAppliedAgentTemplate(
	ctx context.Context, r api.UpdateAppliedAgentTemplateRequestObject,
) (api.UpdateAppliedAgentTemplateResponseObject, error) {
	a, err := h.applying.Update(ctx, uuid.UUID(r.AppliedId), updateRequest(*r.Body))
	if err != nil {
		return nil, err
	}
	return api.UpdateAppliedAgentTemplate200JSONResponse(toWritten(a)), nil
}

// updateRequest is the service's request of the contract's.
func updateRequest(b api.AppliedAgentTemplateUpdate) applying.UpdateRequest {
	r := applying.UpdateRequest{SkillDigests: toDigests(b.SkillDigests), Overwrite: fromIDs(b.Overwrite), Restore: fromIDs(b.Restore)}
	if b.TemplateVersion != nil {
		r.Version = *b.TemplateVersion
	}
	if b.Values != nil {
		r.Values = *b.Values
	}
	return r
}

func toDigests(digests *[]api.AgentTemplateSkillDigest) map[int]string {
	out := map[int]string{}
	if digests != nil {
		for _, d := range *digests {
			out[d.Part] = d.Digest
		}
	}
	return out
}

func fromIDs(ids *[]types.UUID) []uuid.UUID {
	if ids == nil {
		return nil
	}
	out := make([]uuid.UUID, len(*ids))
	for i, id := range *ids {
		out[i] = uuid.UUID(id)
	}
	return out
}

// toContent is what a part says now, in the fields it has.
func toContent(c applying.Content) (*api.AppliedAgentTemplatePartContent, error) {
	out := &api.AppliedAgentTemplatePartContent{
		Name: optionalText(c.Name), Topic: optionalText(c.Topic), Instructions: optionalText(c.Instructions),
		Title: optionalText(c.Title), Markdown: optionalText(c.Markdown),
	}
	if c.Definition != nil {
		raw, err := json.Marshal(c.Definition)
		if err != nil {
			return nil, fmt.Errorf("templates/httpapi: a workflow's definition: %w", err)
		}
		out.Definition = &api.WorkflowDefinition{}
		if err := json.Unmarshal(raw, out.Definition); err != nil {
			return nil, fmt.Errorf("templates/httpapi: a workflow's definition: %w", err)
		}
	}
	if c.Files != nil {
		out.Files = new(toFiles(c.Files))
	}
	if c.Columns != nil {
		out.Columns = new(toColumns(c.Columns))
	}
	return out, nil
}

func toFiles(files []applying.File) []api.AgentTemplateFile {
	out := make([]api.AgentTemplateFile, len(files))
	for i, f := range files {
		out[i] = api.AgentTemplateFile{Path: f.Path, Content: f.Content}
	}
	return out
}

func toColumns(columns []datasets.Column) []api.DataSetColumn {
	out := make([]api.DataSetColumn, len(columns))
	for i, c := range columns {
		out[i] = api.DataSetColumn{Name: c.Name, Type: api.DataSetColumnType(c.Type)}
	}
	return out
}
