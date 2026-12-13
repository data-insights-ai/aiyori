// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identitytest

import (
	"cmp"
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// InsertNotice implements identity.Store.
func (s *Store) InsertNotice(_ context.Context, n identity.Notice) error {
	defer s.lock()()
	if _, ok := s.data.users[n.UserID]; !ok {
		return identity.ErrNotFound
	}
	s.data.notices[n.ID] = n
	return nil
}

// ClaimNotices implements notices.Store; the fake's transactions run one
// at a time, so it locks nothing.
func (s *Store) ClaimNotices(_ context.Context, userID uuid.UUID) ([]identity.Notice, error) {
	defer s.lock()()
	var out []identity.Notice
	for _, n := range s.data.notices {
		if n.UserID == userID {
			out = append(out, n)
		}
	}
	slices.SortFunc(out, func(a, b identity.Notice) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID.String(), b.ID.String()))
	})
	return out, nil
}

// CountNoticeAttempt implements notices.Store.
func (s *Store) CountNoticeAttempt(_ context.Context, id uuid.UUID) (int, error) {
	defer s.lock()()
	n, ok := s.data.notices[id]
	if !ok {
		return 0, identity.ErrNotFound
	}
	n.Attempts++
	s.data.notices[id] = n
	return n.Attempts, nil
}

// DeleteNotice implements notices.Store.
func (s *Store) DeleteNotice(_ context.Context, id uuid.UUID) error {
	defer s.lock()()
	delete(s.data.notices, id)
	return nil
}

// Notices returns the account's notices to send as kind, name and
// previous address, for a test's check.
func (s *Store) Notices(userID uuid.UUID) []identity.Notice {
	pending, _ := s.ClaimNotices(context.Background(), userID)
	for i := range pending {
		pending[i].ID, pending[i].CreatedAt = uuid.UUID{}, time.Time{}
	}
	return pending
}
