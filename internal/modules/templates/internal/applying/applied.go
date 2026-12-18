// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package applying

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// List pages through the applied templates the caller sees, newest
// first: those they own or applied and, for an admin, those without
// owner. next is the cursor of the following page, "" after the last.
func (s *Service) List(ctx context.Context, cursor *string, limit int) (out []Applied, next string, err error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, "", err
	}
	before, err := paging.Cursor(cursor, templates.ErrInvalidInput)
	if err != nil {
		return nil, "", err
	}
	limit = paging.Limit(limit)
	out, err = s.p.Store.Visible(ctx, p.UserID, p.ActsAsAdmin(), before, limit+1)
	if err != nil {
		return nil, "", err
	}
	if len(out) > limit {
		out = out[:limit]
		next = out[limit-1].ID.String()
	}
	return out, next, nil
}

// Get is one applied template the caller sees; another is
// templates.ErrNotFound.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Applied, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Applied{}, err
	}
	a, err := s.p.Store.Applied(ctx, id)
	if err != nil {
		return Applied{}, err
	}
	if !sees(p, a) {
		return Applied{}, templates.ErrNotFound
	}
	return a, nil
}

func sees(p identity.Principal, a Applied) bool {
	if a.OwnerID == p.UserID || a.AppliedBy == p.UserID {
		return true
	}
	return a.OwnerID == (uuid.UUID{}) && p.ActsAsAdmin()
}

// OwnedBy are the applied templates a person owns, for their export.
func (s *Service) OwnedBy(ctx context.Context, person uuid.UUID) ([]Applied, error) {
	return s.p.Store.OwnedBy(ctx, person)
}

// ErasePerson deletes the applied templates a person owns and takes the
// person off the others they applied (ADR 0016).
func (s *Service) ErasePerson(ctx context.Context, person uuid.UUID) error {
	return s.p.Store.ErasePerson(ctx, person)
}
