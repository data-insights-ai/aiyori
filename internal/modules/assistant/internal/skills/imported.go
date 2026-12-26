// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package skills

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// Imported is a skill a connector brings from its server's Skills
// extension, into the scope the connector is bound to: its files, each
// verified against the server's digest, at their paths in the skill.
type Imported struct {
	Scope Scope
	// OwnerID is the channel, person or assistant; zero for the
	// organization.
	OwnerID     uuid.UUID
	ConnectorID uuid.UUID
	// URI is the skill's SKILL.md at the server, which names it there.
	URI   string
	Files []File
}

// Import stores a skill the connector imported, as the caller, who must
// manage its scope. It is a skill like an uploaded one: validated, pinned
// by its digest and used only once someone approves it. Imported again
// with other files it waits for approval again; the same files change
// nothing. Only its connector replaces it.
func (s *Service) Import(ctx context.Context, in Imported) (Skill, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Skill{}, err
	}
	if err := s.refuseChannelInDemo(in.Scope); err != nil {
		return Skill{}, err
	}
	if err := s.Manages(ctx, p, in.Scope, in.OwnerID); err != nil {
		return Skill{}, err
	}
	manifest, files, err := Parse(in.Files)
	if err != nil {
		return Skill{}, err
	}
	skill, err := s.store.SkillOfSource(ctx, in.ConnectorID, in.URI)
	switch {
	case errors.Is(err, assistant.ErrNotFound):
		return s.insertImported(ctx, p, in, manifest, files)
	case err != nil:
		return Skill{}, err
	case skill.Digest == Digest(files):
		return skill, nil
	}
	was := skill.Digest
	skill.Manifest, skill.Digest, skill.Size = manifest, Digest(files), sizeOf(files)
	skill.UpdatedBy, skill.UpdatedAt = p.UserID, s.now()
	ev, err := s.event(ctx, skill)
	if err != nil {
		return Skill{}, err
	}
	if err := s.store.ReplaceSkill(ctx, skill, was, files, ev); err != nil {
		return Skill{}, err
	}
	s.record(ctx, audit.SkillReplaced, skill)
	return skill, nil
}

func (s *Service) insertImported(ctx context.Context, p identity.Principal, in Imported, manifest Manifest, files []File) (Skill, error) {
	now := s.now()
	skill := Skill{
		ID: uuid.NewV7(), Scope: in.Scope, OwnerID: in.OwnerID, Manifest: manifest, Digest: Digest(files), Size: sizeOf(files),
		CreatedBy: p.UserID, CreatedAt: now, UpdatedBy: p.UserID, UpdatedAt: now,
		Source: &Source{ConnectorID: in.ConnectorID, URI: in.URI},
	}
	if in.Scope == ScopeOrganization {
		skill.OwnerID = uuid.Nil()
	}
	ev, err := s.event(ctx, skill)
	if err != nil {
		return Skill{}, err
	}
	if err := s.store.InsertSkill(ctx, skill, files, ev); err != nil {
		return Skill{}, err
	}
	s.record(ctx, audit.SkillCreated, skill)
	return skill, nil
}
