// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Bind hands the service the scopes of the assistant module, which needs
// this module and so is built after it; the api binds them before it
// serves.
func (s *Service) Bind(scopes Scopes) { s.scopes = scopes }

// Bind hands the runtime's importer the assistant module's scopes and
// skills, as Service.Bind does in the api.
func (r *Runtime) Bind(scopes Scopes, skills Skills) { r.scopes, r.skills = scopes, skills }

// Bound are the scopes and skills Bind handed the runtime, the importer's
// (internal/importing).
func (r *Runtime) Bound() (Scopes, Skills) { return r.scopes, r.skills }

// unbound are the scopes before Bind: nobody manages any, and nobody
// hears of a change.
type unbound struct{}

// Manages implements Scopes.
func (unbound) Manages(context.Context, identity.Principal, Scope, uuid.UUID) error {
	return ErrForbidden
}

// Audience implements Scopes.
func (unbound) Audience(context.Context, Scope, uuid.UUID) ([]string, error) { return nil, nil }

// OwnerOf implements Scopes.
func (unbound) OwnerOf(context.Context, uuid.UUID) (*uuid.UUID, error) { return nil, ErrNotFound }

// noSkills are the skills before Bind: an import stores none.
type noSkills struct{}

// Bounds implements Skills.
func (noSkills) Bounds() (int, int64) { return 0, 0 }

// Frontmatter implements Skills.
func (noSkills) Frontmatter([]byte) (map[string]any, error) { return nil, ErrInvalidInput }

// Import implements Skills.
func (noSkills) Import(context.Context, ImportedSkill) error { return ErrForbidden }
