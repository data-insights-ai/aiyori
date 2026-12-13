// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package skills

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// ForConnectors answers the connectors module's Scopes and Skills with
// the service: a connector is bound to the scopes a skill is, managed by
// the same people, and its import stores skills here.
type ForConnectors struct{ *Service }

var (
	_ connectors.Scopes = ForConnectors{}
	_ connectors.Skills = ForConnectors{}
)

// Manages implements connectors.Scopes.
func (f ForConnectors) Manages(ctx context.Context, p identity.Principal, scope connectors.Scope, owner uuid.UUID) error {
	return connectorError(f.Service.Manages(ctx, p, Scope(scope), owner))
}

// Audience implements connectors.Scopes.
func (f ForConnectors) Audience(ctx context.Context, scope connectors.Scope, owner uuid.UUID) ([]string, error) {
	topics, err := f.Service.Audience(ctx, Scope(scope), owner)
	return topics, connectorError(err)
}

// OwnerOf implements connectors.Scopes.
func (f ForConnectors) OwnerOf(ctx context.Context, assistantID uuid.UUID) (*uuid.UUID, error) {
	owner, err := f.assistants.OwnerOf(ctx, assistantID)
	return owner, connectorError(err)
}

// Bounds implements connectors.Skills.
func (ForConnectors) Bounds() (int, int64) { return MaxFiles, MaxSize }

// Frontmatter implements connectors.Skills.
func (ForConnectors) Frontmatter(content []byte) (map[string]any, error) {
	front, err := Frontmatter(content)
	return front, connectorError(err)
}

// Import implements connectors.Skills.
func (f ForConnectors) Import(ctx context.Context, in connectors.ImportedSkill) error {
	files := make([]File, len(in.Files))
	for i, file := range in.Files {
		files[i] = File{Path: file.Path, Content: file.Content}
	}
	_, err := f.Service.Import(ctx, Imported{Scope: Scope(in.Scope), OwnerID: in.OwnerID, ConnectorID: in.ConnectorID, URI: in.URI, Files: files})
	return connectorError(err)
}

// RemoveImportedBy removes the skills a connector imported, once the
// connectors module tells that it went (connectors.Removed): they go
// with it, each telling its scope's audience (skill.updated) in the
// deletion's transaction, so their lists refresh after it. Hearing it
// twice removes nothing more and tells nobody.
func (s *Service) RemoveImportedBy(ctx context.Context, connectorID uuid.UUID) error {
	return s.store.DeleteSkillsOfSource(ctx, connectorID, func(skill Skill) assistant.Event { return s.systemEvent(ctx, skill) })
}

// connectorError is err as the connectors module reads it: the
// assistant's errors as its own, still wrapping err.
func connectorError(err error) error {
	for _, m := range []struct{ from, to error }{
		{assistant.ErrNotFound, connectors.ErrNotFound}, {assistant.ErrForbidden, connectors.ErrForbidden},
		{assistant.ErrInvalidInput, connectors.ErrInvalidInput}, {assistant.ErrConflict, connectors.ErrConflict},
	} {
		if errors.Is(err, m.from) {
			return fmt.Errorf("%w: %w", m.to, err)
		}
	}
	return err
}
