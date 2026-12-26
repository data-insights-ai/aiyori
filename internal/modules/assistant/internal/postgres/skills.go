// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills/proposals"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Skills implements skills.Store on the schema assistant.
type Skills struct {
	changes changes
}

// NewSkills returns the skills' store on a pool or a connection: storing
// a skill, its files and its change is one transaction.
func NewSkills(db *pgxbackend.Pool, opts ...Option,
) *Skills {
	return &Skills{changes: newChanges(db, opts)}
}

// InsertSkill implements skills.Store.
func (s *Skills) InsertSkill(ctx context.Context, skill skills.Skill, files []skills.File, ch assistant.Event) error {
	return s.changes.inTx(ctx, ch, func(q *gen.Queries) error {
		err := q.InsertSkill(ctx, gen.InsertSkillParams{
			ID: skill.ID, Scope: string(skill.Scope), OwnerID: skillOwner(skill), Name: skill.Name, Description: skill.Description,
			License: skill.License, Compatibility: skill.Compatibility, AllowedTools: skill.AllowedTools, Network: string(skill.Network),
			Scripts: skill.Scripts, Digest: skill.Digest, Size: skill.Size, CreatedBy: skill.CreatedBy, CreatedAt: skill.CreatedAt,
			UpdatedBy: skill.UpdatedBy, UpdatedAt: skill.UpdatedAt, SourceConnectorID: sourceConnector(skill), SourceUri: sourceURI(skill),
			CpuMillis: safecast.IntToInt32(skill.Resources.CPUMillis),
			MemoryMib: safecast.IntToInt32(skill.Resources.MemoryMiB), TimeoutSeconds: safecast.Int64ToInt32(int64(skill.Resources.Timeout / time.Second)),
			Api: string(skill.API),
		})
		if err != nil {
			return nameTaken(err)
		}
		return insertFiles(ctx, q, skill.ID, files)
	})
}

// ReplaceSkill implements skills.Store.
func (s *Skills) ReplaceSkill(ctx context.Context, skill skills.Skill, was string, files []skills.File, ch assistant.Event) error {
	return s.changes.inTx(ctx, ch, func(q *gen.Queries) error {
		now, err := q.SkillDigestForUpdate(ctx, skill.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return assistant.ErrNotFound
		}
		if err != nil {
			return err
		}
		if now != was {
			return fmt.Errorf("%w: the skill changed; read it again", assistant.ErrConflict)
		}
		_, err = q.ReplaceSkill(ctx, gen.ReplaceSkillParams{
			ID: skill.ID, Name: skill.Name, Description: skill.Description, License: skill.License, Compatibility: skill.Compatibility,
			AllowedTools: skill.AllowedTools, Network: string(skill.Network), Scripts: skill.Scripts, Digest: skill.Digest, Size: skill.Size,
			UpdatedBy: skill.UpdatedBy, UpdatedAt: skill.UpdatedAt, CpuMillis: safecast.IntToInt32(skill.Resources.CPUMillis),
			MemoryMib: safecast.IntToInt32(skill.Resources.MemoryMiB), TimeoutSeconds: safecast.Int64ToInt32(int64(skill.Resources.Timeout / time.Second)),
			Api: string(skill.API),
		})
		if err != nil {
			return nameTaken(err)
		}
		if err := q.DeleteSkillFiles(ctx, skill.ID); err != nil {
			return err
		}
		return insertFiles(ctx, q, skill.ID, files)
	})
}

func insertFiles(ctx context.Context, q *gen.Queries, id uuid.UUID, files []skills.File) error {
	for _, f := range files {
		if err := q.InsertSkillFile(ctx, gen.InsertSkillFileParams{SkillID: id, Path: f.Path, Content: f.Content}); err != nil {
			return err
		}
	}
	return nil
}

// nameTaken is a clash of names within a scope as assistant.ErrConflict.
func nameTaken(err error) error {
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.Code == "23505" {
		return fmt.Errorf("%w: name: its scope has a skill of this name", assistant.ErrConflict)
	}
	return err
}

// ApproveSkill implements skills.Store.
func (s *Skills) ApproveSkill(ctx context.Context, id uuid.UUID, digest string, by uuid.UUID, at time.Time, ch assistant.Event) error {
	return s.changes.inTx(ctx, ch, func(q *gen.Queries) error {
		n, err := q.ApproveSkill(ctx, gen.ApproveSkillParams{ID: id, Digest: &digest, ApprovedBy: &by, ApprovedAt: &at})
		if err == nil && n == 0 {
			return fmt.Errorf("%w: digest: the skill changed; read it again", assistant.ErrConflict)
		}
		return err
	})
}

// DeleteSkill implements skills.Store: the proposals for the skill go
// with it, and the notifications of them are settled.
func (s *Skills) DeleteSkill(ctx context.Context, id uuid.UUID, ch assistant.Event) error {
	return s.changes.inTxTold(ctx, func(q *gen.Queries) ([]assistant.Event, []notify.Message, error) {
		gone, err := q.DeleteSkillProposalsOfSkills(ctx, []uuid.UUID{id})
		if err != nil {
			return nil, nil, err
		}
		n, err := q.DeleteSkill(ctx, id)
		if err == nil && n == 0 {
			return nil, nil, assistant.ErrNotFound
		}
		var told []notify.Message
		for _, g := range gone {
			told = append(told, proposals.Settled(g.ID, g.Recipients)...)
		}
		return []assistant.Event{ch}, told, err
	})
}

// Skill implements skills.Store.
func (s *Skills) Skill(ctx context.Context, id uuid.UUID) (skills.Skill, error) {
	row, err := s.q(ctx).Skill(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return skills.Skill{}, assistant.ErrNotFound
	}
	return toSkill(row), err
}

// Skills implements skills.Store.
func (s *Skills) Skills(ctx context.Context, scope skills.Scope, owners []uuid.UUID) ([]skills.Skill, error) {
	var rows []gen.AssistantSkill
	var err error
	if owners == nil {
		rows, err = s.q(ctx).SkillsOfScope(ctx, string(scope))
	} else {
		rows, err = s.q(ctx).SkillsOfOwners(ctx, gen.SkillsOfOwnersParams{Scope: string(scope), Owners: owners})
	}
	return toSkills(rows), err
}

// ApprovedSkills implements skills.Store.
func (s *Skills) ApprovedSkills(ctx context.Context, sc runs.SkillScopes) ([]skills.Skill, error) {
	rows, err := s.q(ctx).ApprovedSkills(ctx, gen.ApprovedSkillsParams{
		ChannelID: nullable(sc.ChannelID), PersonID: nullable(sc.PersonID), AssistantID: nullable(sc.AssistantID),
	})
	return toSkills(rows), err
}

// Files implements skills.Store.
func (s *Skills) Files(ctx context.Context, id uuid.UUID) ([]skills.File, error) {
	rows, err := s.q(ctx).SkillFiles(ctx, id)
	out := make([]skills.File, len(rows))
	for i, r := range rows {
		out[i] = skills.File{Path: r.Path, Content: r.Content}
	}
	return out, err
}

func skillOwner(skill skills.Skill) *uuid.UUID {
	if skill.Scope == skills.ScopeOrganization {
		return nil
	}
	return &skill.OwnerID
}

func toSkills(rows []gen.AssistantSkill) []skills.Skill {
	out := make([]skills.Skill, len(rows))
	for i, r := range rows {
		out[i] = toSkill(r)
	}
	return out
}

func toSkill(r gen.AssistantSkill) skills.Skill {
	s := skills.Skill{
		ID: r.ID, Scope: skills.Scope(r.Scope),
		Name: r.Name, Description: r.Description, License: r.License, Compatibility: r.Compatibility, AllowedTools: r.AllowedTools,
		Network: skills.Network(r.Network), Scripts: r.Scripts, API: skills.API(r.Api),
		Resources: runs.Resources{
			CPUMillis: int(r.CpuMillis), MemoryMiB: int(r.MemoryMib), Timeout: time.Duration(r.TimeoutSeconds) * time.Second,
		},
		Digest: r.Digest, Size: r.Size, ApprovedAt: r.ApprovedAt,
		CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, UpdatedBy: r.UpdatedBy, UpdatedAt: r.UpdatedAt,
	}
	if r.OwnerID != nil {
		s.OwnerID = *r.OwnerID
	}
	if r.ApprovedDigest != nil {
		s.ApprovedDigest = *r.ApprovedDigest
	}
	if r.ApprovedBy != nil {
		s.ApprovedBy = *r.ApprovedBy
	}
	if r.SourceConnectorID != nil && r.SourceUri != nil {
		s.Source = &skills.Source{ConnectorID: *r.SourceConnectorID, URI: *r.SourceUri}
	}
	return s
}

// SkillOfSource implements skills.Store.
func (s *Skills) SkillOfSource(ctx context.Context, connectorID uuid.UUID, uri string) (skills.Skill, error) {
	row, err := s.q(ctx).SkillOfSource(ctx, gen.SkillOfSourceParams{SourceConnectorID: &connectorID, SourceUri: &uri})
	if errors.Is(err, pgx.ErrNoRows) {
		return skills.Skill{}, assistant.ErrNotFound
	}
	return toSkill(row), err
}

// DeleteSkillsOfSource implements skills.Store.
func (s *Skills) DeleteSkillsOfSource(ctx context.Context, connectorID uuid.UUID, eventOf func(skills.Skill) assistant.Event) error {
	return s.changes.inTxOf(ctx, func(q *gen.Queries) ([]assistant.Event, error) {
		rows, err := q.DeleteSkillsOfSource(ctx, &connectorID)
		if err != nil {
			return nil, err
		}
		evs := make([]assistant.Event, 0, len(rows))
		for _, skill := range toSkills(rows) {
			evs = append(evs, eventOf(skill))
		}
		return evs, nil
	})
}

func sourceConnector(skill skills.Skill) *uuid.UUID {
	if skill.Source == nil {
		return nil
	}
	return &skill.Source.ConnectorID
}

func sourceURI(skill skills.Skill) *string {
	if skill.Source == nil {
		return nil
	}
	return &skill.Source.URI
}
