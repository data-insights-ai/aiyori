// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identitytest

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/visitors"
)

// The store implements the visitors' port.
var _ visitors.Store = (*Store)(nil)

type demoAccount struct {
	id   uuid.UUID
	kind identity.DemoKind
	at   time.Time
}

// live drops the demo rows whose account is gone, as the foreign key's
// cascade does; an erased account's row stays with its tombstone. They
// are oldest first.
func (d *data) live() []demoAccount {
	live := slices.DeleteFunc(slices.Clone(d.demo), func(a demoAccount) bool {
		_, ok := d.users[a.id]
		_, erased := d.erased[a.id]
		return !ok && !erased
	})
	slices.SortStableFunc(live, func(a, b demoAccount) int { return cmp.Or(a.at.Compare(b.at), a.id.Compare(b.id)) })
	return live
}

// DemoAccountIDs implements identity.Store.
func (s *Store) DemoAccountIDs(_ context.Context) ([]uuid.UUID, error) {
	defer s.lock()()
	var ids []uuid.UUID
	for _, a := range s.data.live() {
		ids = append(ids, a.id)
	}
	return ids, nil
}

// AddDemoAccount implements identity.Store.
func (s *Store) AddDemoAccount(_ context.Context, userID uuid.UUID, kind identity.DemoKind, at time.Time) error {
	defer s.lock()()
	s.data.demo = append(s.data.demo, demoAccount{id: userID, kind: kind, at: at})
	return nil
}

// LockDemoAccounts implements identity.Store: InTx already runs alone on
// its copy.
func (s *Store) LockDemoAccounts(context.Context) error { return nil }

// AnyAccount implements identity.Store.
func (s *Store) AnyAccount(_ context.Context) (bool, error) {
	defer s.lock()()
	return len(s.data.users) > 0, nil
}

// CountDemoVisitors implements identity.Store.
func (s *Store) CountDemoVisitors(_ context.Context) (int, error) {
	defer s.lock()()
	n := 0
	for _, a := range s.data.live() {
		if a.kind == identity.DemoVisitor {
			n++
		}
	}
	return n, nil
}

// EndedDemoVisitors implements identity.Store.
func (s *Store) EndedDemoVisitors(_ context.Context, now, liveSince time.Time) ([]uuid.UUID, error) {
	defer s.lock()()
	var ended []uuid.UUID
	for _, a := range s.data.live() {
		if a.kind != identity.DemoVisitor {
			continue
		}
		live := false
		for _, ss := range s.data.sessions {
			live = live || ss.UserID == a.id && !ss.Revoked && ss.ExpiresAt.After(now) && ss.LastSeenAt.After(liveSince)
		}
		if !live {
			ended = append(ended, a.id)
		}
	}
	return ended, nil
}

// ForgetDemoVisitor implements identity.Store as identity.forget_demo_visitor does.
func (s *Store) ForgetDemoVisitor(_ context.Context, userID uuid.UUID) error {
	defer s.lock()()
	_, erased := s.data.erased[userID]
	if !erased || !slices.ContainsFunc(s.data.live(), func(a demoAccount) bool { return a.id == userID && a.kind == identity.DemoVisitor }) {
		return nil
	}
	maps.DeleteFunc(s.data.signOn.links, func(_ uuid.UUID, l identity.SignOnLink) bool { return l.UserID == userID })
	maps.DeleteFunc(s.data.sessions, func(_ uuid.UUID, ss identity.Session) bool { return ss.UserID == userID })
	delete(s.data.users, userID)
	delete(s.data.erased, userID)
	return nil
}
