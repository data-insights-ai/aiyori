// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package personal

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills/proposals"
)

// OwnSkills adapts the skills service and their proposals to Skills.
type OwnSkills struct {
	Skills    *skills.Service
	Proposals *proposals.Service
}

// PersonalSkills implements Skills.
func (p OwnSkills) PersonalSkills(ctx context.Context, userID uuid.UUID) ([]Skill, error) {
	own, err := p.Skills.PersonalSkills(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]Skill, len(own))
	for i, v := range own {
		files := make([]SkillFile, len(v.Files))
		for j, f := range v.Files {
			files[j] = SkillFile{Path: f.Path, Size: f.Size}
		}
		out[i] = Skill{
			Name: v.Name, Description: v.Description, Network: string(v.Network), Digest: v.Digest, Approved: v.Approved(),
			Body: v.Body, Files: files, CreatedAt: v.CreatedAt,
		}
	}
	return out, nil
}

// EraseSkillsOf implements Skills.
func (p OwnSkills) EraseSkillsOf(ctx context.Context, userID uuid.UUID) error {
	return p.Skills.EraseSkillsOf(ctx, userID)
}

// PersonalProposals implements Skills.
func (p OwnSkills) PersonalProposals(ctx context.Context, userID uuid.UUID) ([]SkillProposal, error) {
	all, err := p.Proposals.PersonalProposals(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]SkillProposal, len(all))
	for i, v := range all {
		files := make([]SkillFile, len(v.Files))
		for j, f := range v.Files {
			files[j] = SkillFile{Path: f.Path, Size: f.Size}
		}
		out[i] = SkillProposal{
			SkillID: v.SkillID, Scope: string(v.Scope), Name: v.Name, Reason: v.Reason, Digest: v.Digest, Body: v.Body, Files: files, CreatedAt: v.CreatedAt,
		}
	}
	return out, nil
}

// EraseProposalsOf implements Skills.
func (p OwnSkills) EraseProposalsOf(ctx context.Context, userID uuid.UUID) error {
	return p.Proposals.EraseProposalsOf(ctx, userID)
}
