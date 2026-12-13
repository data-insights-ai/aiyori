// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package skills

import (
	"context"
	"errors"

	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// access is what a caller does with a skill: manage reads, approves and
// deletes it; rewrite replaces its files.
type access int

const (
	manage access = iota
	rewrite
)

// managed loads a skill the caller may manage; any other is
// assistant.ErrNotFound, so ids reveal nothing. One the caller manages
// but may not rewrite is assistant.ErrForbidden.
func (s *Service) managed(ctx context.Context, id uuid.UUID, a access) (identity.Principal, Skill, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.Principal{}, Skill{}, err
	}
	skill, err := s.store.Skill(ctx, id)
	if err != nil {
		return identity.Principal{}, Skill{}, err
	}
	err = s.Manages(ctx, p, skill.Scope, skill.OwnerID)
	if errors.Is(err, assistant.ErrForbidden) || errors.Is(err, assistant.ErrInvalidInput) {
		return identity.Principal{}, Skill{}, assistant.ErrNotFound
	}
	if err == nil && a == rewrite && !canReplace(p, skill) {
		err = assistant.ErrForbidden
	}
	return p, skill, err
}

func rights(p identity.Principal, skill Skill) Rights {
	return Rights{CanApprove: canApprove(p, skill), CanReplace: canReplace(p, skill)}
}

// canReplace says whether p may replace the files of a skill they
// manage: a person's only that person, an imported one nobody (its
// connector imports it again).
func canReplace(p identity.Principal, skill Skill) bool {
	return skill.Source == nil && (skill.Scope != ScopePerson || skill.OwnerID == p.UserID)
}

// canApprove says whether p may approve skill as it is now.
func canApprove(p identity.Principal, skill Skill) bool {
	return !skill.Approved() && (!skill.NeedsAdmin() || p.ActsAsAdmin())
}
