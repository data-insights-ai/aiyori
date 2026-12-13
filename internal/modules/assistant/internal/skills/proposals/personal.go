// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package proposals

import (
	"context"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
)

// Exported is a proposal in a person's export: with the body of its
// SKILL.md and its files by path and size.
type Exported struct {
	Proposal
	Body  string
	Files []skills.FileInfo
}

// PersonalProposals are the proposals of runs the person asked, and those
// for their own skills, for their export (ADR 0016). It checks no caller.
func (s *Service) PersonalProposals(ctx context.Context, person uuid.UUID) ([]Exported, error) {
	all, err := s.Store.ProposalsOf(ctx, person)
	if err != nil {
		return nil, err
	}
	out := make([]Exported, len(all))
	for i, p := range all {
		files, err := s.Store.Files(ctx, p.ID)
		if err != nil {
			return nil, err
		}
		infos := make([]skills.FileInfo, len(files))
		for j, f := range files {
			infos[j] = skills.FileInfo{Path: f.Path, Size: len(f.Content)}
		}
		out[i] = Exported{Proposal: p, Body: skills.Body(files), Files: infos}
	}
	return out, nil
}

// EraseProposalsOf deletes the proposals of a deleted person's runs and
// for their own skills: their text may come from that person's
// conversations.
func (s *Service) EraseProposalsOf(ctx context.Context, person uuid.UUID) error {
	if err := s.Store.DeleteProposalsOf(ctx, person); err != nil {
		return fmt.Errorf("delete the person's skill proposals: %w", err)
	}
	return nil
}
