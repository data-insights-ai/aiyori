// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills/proposals"
)

// ListSkillProposals implements api.StrictServerInterface.
func (h *Handlers) ListSkillProposals(ctx context.Context, _ api.ListSkillProposalsRequestObject) (api.ListSkillProposalsResponseObject, error) {
	all, err := h.proposals.List(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]api.SkillProposal, len(all))
	for i, p := range all {
		items[i] = toProposal(p)
	}
	return api.ListSkillProposals200JSONResponse{Items: items}, nil
}

// GetSkillProposal implements api.StrictServerInterface.
func (h *Handlers) GetSkillProposal(ctx context.Context, r api.GetSkillProposalRequestObject) (api.GetSkillProposalResponseObject, error) {
	d, err := h.proposals.Get(ctx, uuid.UUID(r.ProposalId))
	if err != nil {
		return nil, err
	}
	files := make([]api.SkillProposalFile, len(d.Files))
	for i, f := range d.Files {
		files[i] = api.SkillProposalFile{Path: f.Path}
		if f.Proposed != nil {
			files[i].Proposed = &f.Proposed
		}
		if f.Current != nil {
			files[i].Current = &f.Current
		}
	}
	return api.GetSkillProposal200JSONResponse{Proposal: toProposal(d.Proposal), SkillDigest: optional(d.SkillDigest), Files: files}, nil
}

// AcceptSkillProposal implements api.StrictServerInterface.
func (h *Handlers) AcceptSkillProposal(ctx context.Context, r api.AcceptSkillProposalRequestObject) (api.AcceptSkillProposalResponseObject, error) {
	var a proposals.Acceptance
	if r.Body.SkillDigest != nil {
		a.SkillDigest = *r.Body.SkillDigest
	}
	var err error
	if r.Body.Files != nil {
		// An empty list is refused as an upload without files is.
		a.Files, err = filesOf(r.Body.Files, nil)
		if a.Files == nil {
			a.Files = []skills.File{}
		}
	}
	if err == nil {
		var v skills.View
		if v, err = h.proposals.Accept(ctx, uuid.UUID(r.ProposalId), a); err == nil {
			return api.AcceptSkillProposal200JSONResponse(toDetails(v)), nil
		}
	}
	if p, ok := refused(ctx, err); ok {
		return api.AcceptSkillProposal422ApplicationProblemPlusJSONResponse{SkillRefusedApplicationProblemPlusJSONResponse: p}, nil
	}
	return nil, err
}

// RejectSkillProposal implements api.StrictServerInterface.
func (h *Handlers) RejectSkillProposal(ctx context.Context, r api.RejectSkillProposalRequestObject) (api.RejectSkillProposalResponseObject, error) {
	if err := h.proposals.Reject(ctx, uuid.UUID(r.ProposalId)); err != nil {
		return nil, err
	}
	return api.RejectSkillProposal204Response{}, nil
}

func toProposal(p proposals.Proposal) api.SkillProposal {
	out := api.SkillProposal{
		Id: types.UUID(p.ID), Scope: api.AgentScopeOf(p.Scope), Name: p.Name, Digest: p.Digest, Size: p.Size, Reason: p.Reason,
		AssistantId: types.UUID(p.AssistantID), CreatedAt: p.CreatedAt,
	}
	if p.SkillID != uuid.Nil() {
		out.SkillId = new(types.UUID(p.SkillID))
	}
	if p.Scope != skills.ScopeOrganization {
		out.OwnerId = new(types.UUID(p.OwnerID))
	}
	if p.RequestedBy != uuid.Nil() {
		out.RequestedBy = new(types.UUID(p.RequestedBy))
	}
	return out
}
