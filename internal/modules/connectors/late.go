// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// Late are the assistant module's skills as the core hands them on
// (module.Core.Skills), read at each call: that module needs this one,
// so it is built after it and provides them instead of being asked.
// Before it does, nobody manages a scope, nobody hears of a change, and
// an import stores no skill.
type Late func() module.Skills

var (
	_ Scopes = Late(nil)
	_ Skills = Late(nil)
)

func (l Late) scopes() Scopes {
	if l != nil {
		if s := l(); s != nil {
			return s
		}
	}
	return unbound{}
}

func (l Late) skills() Skills {
	if l != nil {
		if s := l(); s != nil {
			return s
		}
	}
	return noSkills{}
}

// Manages implements Scopes.
func (l Late) Manages(ctx context.Context, p identity.Principal, scope Scope, owner uuid.UUID) error {
	return l.scopes().Manages(ctx, p, scope, owner)
}

// Audience implements Scopes.
func (l Late) Audience(ctx context.Context, scope Scope, owner uuid.UUID) ([]string, error) {
	return l.scopes().Audience(ctx, scope, owner)
}

// OwnerOf implements Scopes.
func (l Late) OwnerOf(ctx context.Context, assistantID uuid.UUID) (*uuid.UUID, error) {
	return l.scopes().OwnerOf(ctx, assistantID)
}

// Bounds implements Skills.
func (l Late) Bounds() (int, int64) { return l.skills().Bounds() }

// Frontmatter implements Skills.
func (l Late) Frontmatter(content []byte) (map[string]any, error) {
	return l.skills().Frontmatter(content)
}

// Import implements Skills.
func (l Late) Import(ctx context.Context, in ImportedSkill) error { return l.skills().Import(ctx, in) }

// unbound are the scopes before the assistant module provides them:
// nobody manages any, and nobody hears of a change.
type unbound struct{}

// Manages implements Scopes.
func (unbound) Manages(context.Context, identity.Principal, Scope, uuid.UUID) error {
	return ErrForbidden
}

// Audience implements Scopes.
func (unbound) Audience(context.Context, Scope, uuid.UUID) ([]string, error) { return nil, nil }

// OwnerOf implements Scopes.
func (unbound) OwnerOf(context.Context, uuid.UUID) (*uuid.UUID, error) { return nil, ErrNotFound }

// noSkills are the skills before the assistant module provides them: an
// import stores none.
type noSkills struct{}

// Bounds implements Skills.
func (noSkills) Bounds() (int, int64) { return 0, 0 }

// Frontmatter implements Skills.
func (noSkills) Frontmatter([]byte) (map[string]any, error) { return nil, ErrInvalidInput }

// Import implements Skills.
func (noSkills) Import(context.Context, ImportedSkill) error { return ErrForbidden }
