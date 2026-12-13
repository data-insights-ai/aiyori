// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills/proposals"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// SkillProposals implements proposals.Store on the schema assistant.
type SkillProposals struct {
	changes changes
}

// NewSkillProposals returns the proposals' store: storing or ending a
// proposal, telling notify and the screens is one transaction, written
// through WithOutbox.
func NewSkillProposals(db *pgxbackend.Pool, opts ...Option,
) *SkillProposals {
	return &SkillProposals{changes: newChanges(db, opts)}
}

// InsertProposal implements proposals.Store.
func (s *SkillProposals) InsertProposal(ctx context.Context, p proposals.Proposal, files []skills.File, told []notify.Message, ev assistant.Event) error {
	return s.changes.inTxTold(ctx, func(q *gen.Queries) ([]assistant.Event, []notify.Message, error) {
		in := gen.InsertSkillProposalParams{
			ID: p.ID, SkillID: nullable(p.SkillID), Scope: string(p.Scope), Name: p.Name, Digest: p.Digest, Size: p.Size,
			Reason: p.Reason, AssistantID: p.AssistantID, RequestedBy: nullable(p.RequestedBy), RunID: p.RunID, Recipients: p.Recipients,
			CreatedAt: p.CreatedAt,
		}
		if p.Scope != skills.ScopeOrganization {
			in.OwnerID = &p.OwnerID
		}
		if p.BaseDigest != "" {
			in.BaseDigest = &p.BaseDigest
		}
		if err := q.InsertSkillProposal(ctx, in); err != nil {
			return nil, nil, err
		}
		for _, f := range files {
			if err := q.InsertSkillProposalFile(ctx, gen.InsertSkillProposalFileParams{ProposalID: p.ID, Path: f.Path, Content: f.Content}); err != nil {
				return nil, nil, err
			}
		}
		return []assistant.Event{ev}, told, nil
	})
}

// Proposal implements proposals.Store.
func (s *SkillProposals) Proposal(ctx context.Context, id uuid.UUID) (proposals.Proposal, error) {
	row, err := s.q(ctx).SkillProposal(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return proposals.Proposal{}, assistant.ErrNotFound
	}
	return toProposal(row), err
}

// Files implements proposals.Store.
func (s *SkillProposals) Files(ctx context.Context, id uuid.UUID) ([]skills.File, error) {
	rows, err := s.q(ctx).SkillProposalFiles(ctx, id)
	out := make([]skills.File, len(rows))
	for i, r := range rows {
		out[i] = skills.File{Path: r.Path, Content: r.Content}
	}
	return out, err
}

// Proposals implements proposals.Store.
func (s *SkillProposals) ProposalsFor(ctx context.Context, person uuid.UUID, admin bool, limit int) ([]proposals.Proposal, error) {
	rows, err := s.q(ctx).SkillProposalsFor(ctx, gen.SkillProposalsForParams{Person: person, Admin: admin, Max: safecast.IntToInt32(min(limit, 10000))})
	return toProposals(rows), err
}

// Pending implements proposals.Store.
func (s *SkillProposals) Pending(ctx context.Context, id uuid.UUID, scope skills.Scope, owner uuid.UUID) (int, error) {
	n, err := s.q(ctx).PendingSkillProposals(ctx, gen.PendingSkillProposalsParams{SkillID: nullable(id), Scope: string(scope), OwnerID: nullable(owner)})
	return int(n), err
}

// DeleteProposal implements proposals.Store.
func (s *SkillProposals) DeleteProposal(ctx context.Context, id uuid.UUID, ev assistant.Event) error {
	return s.changes.inTxTold(ctx, func(q *gen.Queries) ([]assistant.Event, []notify.Message, error) {
		gone, err := q.DeleteSkillProposal(ctx, id)
		if err != nil {
			return nil, nil, err
		}
		if len(gone) == 0 {
			return nil, nil, assistant.ErrNotFound
		}
		return []assistant.Event{ev}, proposals.Settled(gone[0].ID, gone[0].Recipients), nil
	})
}

// ProposalsOf implements proposals.Store.
func (s *SkillProposals) ProposalsOf(ctx context.Context, person uuid.UUID) ([]proposals.Proposal, error) {
	rows, err := s.q(ctx).SkillProposalsOfPerson(ctx, person)
	return toProposals(rows), err
}

// DeleteProposalsOf implements proposals.Store.
func (s *SkillProposals) DeleteProposalsOf(ctx context.Context, person uuid.UUID) error {
	return s.changes.inTxTold(ctx, func(q *gen.Queries) ([]assistant.Event, []notify.Message, error) {
		gone, err := q.DeleteSkillProposalsOfPerson(ctx, person)
		var told []notify.Message
		for _, g := range gone {
			told = append(told, proposals.Settled(g.ID, g.Recipients)...)
		}
		return nil, told, err
	})
}

func toProposals(rows []gen.AssistantSkillProposal) []proposals.Proposal {
	out := make([]proposals.Proposal, len(rows))
	for i, r := range rows {
		out[i] = toProposal(r)
	}
	return out
}

func toProposal(r gen.AssistantSkillProposal) proposals.Proposal {
	p := proposals.Proposal{
		ID: r.ID, Scope: skills.Scope(r.Scope), Name: r.Name, Digest: r.Digest, Size: r.Size, Reason: r.Reason,
		AssistantID: r.AssistantID, RunID: r.RunID, Recipients: r.Recipients, CreatedAt: r.CreatedAt,
	}
	if r.SkillID != nil {
		p.SkillID = *r.SkillID
	}
	if r.OwnerID != nil {
		p.OwnerID = *r.OwnerID
	}
	if r.BaseDigest != nil {
		p.BaseDigest = *r.BaseDigest
	}
	if r.RequestedBy != nil {
		p.RequestedBy = *r.RequestedBy
	}
	return p
}
