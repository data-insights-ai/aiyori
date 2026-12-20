// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"bytes"
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
)

// ListSkills implements api.StrictServerInterface.
func (h *Handlers) ListSkills(ctx context.Context, r api.ListSkillsRequestObject) (api.ListSkillsResponseObject, error) {
	all, err := h.skills.List(ctx, skills.Filter{Scope: skills.Scope(r.Params.Scope.Stored()), OwnerID: (*uuid.UUID)(r.Params.OwnerId)})
	if err != nil {
		return nil, err
	}
	items := make([]api.Skill, len(all))
	for i, s := range all {
		items[i] = toSkill(s.Skill, s.Rights)
	}
	return api.ListSkills200JSONResponse{Items: items}, nil
}

// CreateSkill implements api.StrictServerInterface.
func (h *Handlers) CreateSkill(ctx context.Context, r api.CreateSkillRequestObject) (api.CreateSkillResponseObject, error) {
	b := r.Body
	files, err := filesOf(b.Files, b.Archive)
	if err == nil {
		var v skills.View
		in := skills.NewSkill{Scope: skills.Scope(b.Scope.Stored()), Files: files}
		if b.OwnerId != nil {
			in.OwnerID = uuid.UUID(*b.OwnerId)
		}
		if v, err = h.skills.Create(ctx, in); err == nil {
			return api.CreateSkill201JSONResponse(toDetails(v)), nil
		}
	}
	if p, ok := refused(ctx, err); ok {
		return api.CreateSkill422ApplicationProblemPlusJSONResponse{SkillRefusedApplicationProblemPlusJSONResponse: p}, nil
	}
	return nil, err
}

// GetSkill implements api.StrictServerInterface.
func (h *Handlers) GetSkill(ctx context.Context, r api.GetSkillRequestObject) (api.GetSkillResponseObject, error) {
	v, err := h.skills.Skill(ctx, uuid.UUID(r.SkillId))
	if err != nil {
		return nil, err
	}
	return api.GetSkill200JSONResponse(toDetails(v)), nil
}

// GetSkillFile implements api.StrictServerInterface.
func (h *Handlers) GetSkillFile(ctx context.Context, r api.GetSkillFileRequestObject) (api.GetSkillFileResponseObject, error) {
	f, err := h.skills.File(ctx, uuid.UUID(r.SkillId), r.Params.Path)
	if err != nil {
		return nil, err
	}
	return api.GetSkillFile200ApplicationoctetStreamResponse{Body: bytes.NewReader(f.Content), ContentLength: int64(len(f.Content))}, nil
}

// ReplaceSkillFiles implements api.StrictServerInterface.
func (h *Handlers) ReplaceSkillFiles(ctx context.Context, r api.ReplaceSkillFilesRequestObject) (api.ReplaceSkillFilesResponseObject, error) {
	files, err := filesOf(r.Body.Files, r.Body.Archive)
	if err == nil {
		var v skills.View
		if v, err = h.skills.Replace(ctx, uuid.UUID(r.SkillId), files); err == nil {
			return api.ReplaceSkillFiles200JSONResponse(toDetails(v)), nil
		}
	}
	if p, ok := refused(ctx, err); ok {
		return api.ReplaceSkillFiles422ApplicationProblemPlusJSONResponse{SkillRefusedApplicationProblemPlusJSONResponse: p}, nil
	}
	return nil, err
}

// ApproveSkill implements api.StrictServerInterface.
func (h *Handlers) ApproveSkill(ctx context.Context, r api.ApproveSkillRequestObject) (api.ApproveSkillResponseObject, error) {
	v, err := h.skills.Approve(ctx, uuid.UUID(r.SkillId), r.Body.Digest)
	if err != nil {
		return nil, err
	}
	return api.ApproveSkill200JSONResponse(toDetails(v)), nil
}

// DeleteSkill implements api.StrictServerInterface.
func (h *Handlers) DeleteSkill(ctx context.Context, r api.DeleteSkillRequestObject) (api.DeleteSkillResponseObject, error) {
	if err := h.skills.Delete(ctx, uuid.UUID(r.SkillId)); err != nil {
		return nil, err
	}
	return api.DeleteSkill204Response{}, nil
}

// filesOf is the files of a request, or of its archive: exactly one of
// them.
func filesOf(files *[]api.SkillFile, archive *[]byte) ([]skills.File, error) {
	switch {
	case (files == nil) == (archive == nil):
		return nil, &skills.Invalid{Reason: skills.ReasonEmpty, Where: "files, archive"}
	case archive != nil:
		return skills.Unpack(*archive)
	}
	out := make([]skills.File, len(*files))
	for i, f := range *files {
		out[i] = skills.File{Path: f.Path, Content: f.Content}
	}
	return out, nil
}

// refused is the problem of a skill the format refuses.
func refused(ctx context.Context, err error) (api.SkillRefusedApplicationProblemPlusJSONResponse, bool) {
	invalid, ok := errors.AsType[*skills.Invalid](err)
	if !ok {
		return api.SkillRefusedApplicationProblemPlusJSONResponse{}, false
	}
	problem := api.ProblemUnprocessable.Problem(ctx, invalid.Error())
	p := api.SkillRefusedApplicationProblemPlusJSONResponse{
		Type: problem.Type, Title: problem.Title, Status: problem.Status, Detail: problem.Detail, Instance: problem.Instance,
		Reason: api.SkillProblemReason(invalid.Reason),
	}
	if invalid.Where != "" {
		p.Where = &invalid.Where
	}
	return p, true
}

func toDetails(v skills.View) api.SkillDetails {
	files := make([]api.SkillFileInfo, len(v.Files))
	for i, f := range v.Files {
		files[i] = api.SkillFileInfo{Path: f.Path, Size: f.Size}
	}
	return api.SkillDetails{Skill: toSkill(v.Skill, v.Rights), Files: files, Body: v.Body}
}

func toSkill(s skills.Skill, r skills.Rights) api.Skill {
	out := api.Skill{
		Id: types.UUID(s.ID), Scope: api.AgentScopeOf(s.Scope), Name: s.Name, Description: s.Description,
		License: optional(s.License), Compatibility: optional(s.Compatibility), AllowedTools: optional(s.AllowedTools),
		Network: api.SkillNetwork(s.Network), Scripts: s.Scripts, Digest: s.Digest, Size: s.Size,
		Resources: api.SkillResources{
			CpuMillis: s.Resources.CPUMillis, MemoryMiB: s.Resources.MemoryMiB, TimeoutSeconds: int(s.Resources.Timeout / time.Second),
		},
		Approved: s.Approved(), ApprovedDigest: optional(s.ApprovedDigest), ApprovedAt: s.ApprovedAt,
		NeedsAdmin: s.NeedsAdmin(), CanApprove: r.CanApprove, CanReplace: r.CanReplace,
		CreatedBy: types.UUID(s.CreatedBy), CreatedAt: s.CreatedAt, UpdatedBy: types.UUID(s.UpdatedBy), UpdatedAt: s.UpdatedAt,
	}
	if s.API != skills.APINone {
		out.Api = new(api.SkillApi(s.API))
	}
	if s.Scope != skills.ScopeOrganization {
		owner := types.UUID(s.OwnerID)
		out.OwnerId = &owner
	}
	if s.ApprovedDigest != "" {
		by := types.UUID(s.ApprovedBy)
		out.ApprovedBy = &by
	}
	if s.Source != nil {
		out.Source = &struct {
			ConnectorId types.UUID `json:"connectorId"`
			Uri         string     `json:"uri"`
		}{ConnectorId: types.UUID(s.Source.ConnectorID), Uri: s.Source.URI}
	}
	return out
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
