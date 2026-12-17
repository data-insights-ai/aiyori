// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// ListAll returns up to limit of the workspace's workflows after a
// cursor, by id, for an admin: the admins' overview, which they manage
// all of. A key limited to channels sees only those whose every place is
// one of them. next is the cursor of the page after, counted on the
// workflows read; zero when there is none.
func (s *Service) ListAll(ctx context.Context, after uuid.UUID, limit int) (out []Workflow, next uuid.UUID, err error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, uuid.UUID{}, err
	}
	if !p.ActsAsAdmin() {
		return nil, uuid.UUID{}, ErrForbidden
	}
	all, err := s.p.Store.All(ctx, after, limit)
	if err != nil {
		return nil, uuid.UUID{}, err
	}
	if n := len(all); n > 0 && n == limit {
		next = all[n-1].ID
	}
	out = all[:0]
	for _, w := range all {
		if reaches(p, w) {
			w.Manageable = true
			out = append(out, w)
		}
	}
	return out, next, nil
}
