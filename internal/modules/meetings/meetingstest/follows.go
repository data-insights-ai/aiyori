// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package meetingstest

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
)

// CallSettings implements meetings.Store.
func (s *Store) CallSettings(_ context.Context, tool meetings.Tool) (meetings.CallSettings, error) {
	defer s.lock()()
	c, ok := s.data().settings[tool]
	if !ok {
		return meetings.CallSettings{}, meetings.ErrNotFound
	}
	return c, nil
}

// PutCallSettings implements meetings.Store.
func (s *Store) PutCallSettings(_ context.Context, c meetings.CallSettings) error {
	defer s.lock()()
	c.AccountID = s.data().settings[c.Tool].AccountID // the upsert keeps it
	s.data().settings[c.Tool] = c
	return nil
}

// SetCallAccount implements meetings.Store.
func (s *Store) SetCallAccount(_ context.Context, tool meetings.Tool, accountID uuid.UUID) (uuid.UUID, error) {
	defer s.lock()()
	c, ok := s.data().settings[tool]
	if !ok {
		return uuid.UUID{}, meetings.ErrNotFound
	}
	c.AccountID = cmp.Or(c.AccountID, accountID)
	s.data().settings[tool] = c
	return c.AccountID, nil
}

// DeleteCallSettings implements meetings.Store.
func (s *Store) DeleteCallSettings(_ context.Context, tool meetings.Tool) error {
	defer s.lock()()
	delete(s.data().settings, tool)
	return nil
}

// InsertCall implements meetings.Store.
func (s *Store) InsertCall(_ context.Context, c meetings.FollowedCall) (bool, error) {
	defer s.lock()()
	for _, other := range s.data().calls {
		if other.Tool == c.Tool && other.Space == c.Space {
			return false, nil
		}
	}
	s.data().calls[c.ID] = c
	return true, nil
}

// CallBySpace implements meetings.Store.
func (s *Store) CallBySpace(_ context.Context, tool meetings.Tool, space string) (meetings.FollowedCall, error) {
	defer s.lock()()
	for _, c := range s.data().calls {
		if c.Tool == tool && c.Space == space {
			return c, nil
		}
	}
	return meetings.FollowedCall{}, meetings.ErrNotFound
}

// CallByID implements meetings.Store.
func (s *Store) CallByID(_ context.Context, id uuid.UUID) (meetings.FollowedCall, error) {
	defer s.lock()()
	c, ok := s.data().calls[id]
	if !ok {
		return c, meetings.ErrNotFound
	}
	return c, nil
}

// CallsDue implements meetings.Store.
func (s *Store) CallsDue(_ context.Context, now time.Time, limit int) ([]meetings.FollowedCall, error) {
	out := s.calls(func(c meetings.FollowedCall) bool { return !c.DueAt.After(now) && c.FollowUntil.After(now) })
	slices.SortFunc(out, func(a, b meetings.FollowedCall) int { return a.DueAt.Compare(b.DueAt) })
	return out[:min(limit, len(out))], nil
}

// CallsOf implements meetings.Store.
func (s *Store) CallsOf(_ context.Context, userID uuid.UUID) ([]meetings.FollowedCall, error) {
	return s.calls(func(c meetings.FollowedCall) bool { return c.UserID == userID }), nil
}

func (s *Store) calls(keep func(meetings.FollowedCall) bool) []meetings.FollowedCall {
	defer s.lock()()
	var out []meetings.FollowedCall
	for _, c := range s.data().calls {
		if keep(c) {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b meetings.FollowedCall) int { return a.ID.Compare(b.ID) })
	return out
}

// SetCallSubscription implements meetings.Store.
func (s *Store) SetCallSubscription(_ context.Context, id uuid.UUID, sub meetings.Subscription, due time.Time) error {
	defer s.lock()()
	if c, ok := s.data().calls[id]; ok {
		c.Subscription, c.ExpiresAt, c.DueAt = sub.Name, &sub.Expires, due
		s.data().calls[id] = c
	}
	return nil
}

// DelayCall implements meetings.Store.
func (s *Store) DelayCall(_ context.Context, id uuid.UUID, due time.Time) error {
	defer s.lock()()
	if c, ok := s.data().calls[id]; ok {
		c.DueAt = due
		s.data().calls[id] = c
	}
	return nil
}

// DeleteCallsBefore implements meetings.Store.
func (s *Store) DeleteCallsBefore(_ context.Context, t time.Time) (int64, error) {
	defer s.lock()()
	return s.dropCalls(func(c meetings.FollowedCall) bool { return !c.FollowUntil.After(t) }), nil
}

// dropCalls deletes the calls drop names with their imports, as the
// foreign keys cascade; under the lock.
func (s *Store) dropCalls(drop func(meetings.FollowedCall) bool) int64 {
	n := len(s.data().calls)
	maps.DeleteFunc(s.data().calls, func(_ uuid.UUID, c meetings.FollowedCall) bool { return drop(c) })
	maps.DeleteFunc(s.data().callImports, func(_ uuid.UUID, i meetings.CallImport) bool {
		_, ok := s.data().calls[i.CallID]
		return !ok
	})
	return int64(n - len(s.data().calls))
}

// InsertCallImport implements meetings.Store.
func (s *Store) InsertCallImport(_ context.Context, i meetings.CallImport) (bool, error) {
	defer s.lock()()
	if _, ok := s.data().calls[i.CallID]; !ok {
		return false, meetings.ErrNotFound
	}
	for _, other := range s.data().callImports {
		if other.CallID == i.CallID && other.Transcript == i.Transcript {
			return false, nil
		}
	}
	i.Status, i.Attempts, i.Error, i.MessageID = meetings.ImportPending, 0, "", uuid.UUID{}
	i.CreatedAt, i.UpdatedAt = *i.NextAttemptAt, *i.NextAttemptAt
	s.data().callImports[i.ID] = i
	return true, nil
}

// ClaimDueCallImport implements meetings.Store.
func (s *Store) ClaimDueCallImport(_ context.Context, now, leaseUntil time.Time, messageID uuid.UUID) (meetings.CallImport, bool, error) {
	defer s.lock()()
	i, ok := claimDue(s.data().callImports, callImportSlot, now, leaseUntil, messageID)
	return i, ok, nil
}

// FinishCallImport implements meetings.Store.
func (s *Store) FinishCallImport(_ context.Context, i meetings.CallImport, lease time.Time) error {
	defer s.lock()()
	return finish(s.data().callImports, callImportSlot, i, lease)
}

// CallImports returns the calls' imports stored so far.
func (s *Store) CallImports() []meetings.CallImport {
	defer s.lock()()
	return slices.Collect(maps.Values(s.data().callImports))
}

// CallBySubscription implements meetings.Store.
func (s *Store) CallBySubscription(_ context.Context, tool meetings.Tool, name string) (meetings.FollowedCall, error) {
	defer s.lock()()
	for _, c := range s.data().calls {
		if c.Tool == tool && c.Subscription == name {
			return c, nil
		}
	}
	return meetings.FollowedCall{}, meetings.ErrNotFound
}

// DeleteCall implements meetings.Store.
func (s *Store) DeleteCall(_ context.Context, id uuid.UUID) error {
	defer s.lock()()
	s.dropCalls(func(c meetings.FollowedCall) bool { return c.ID == id })
	return nil
}

// DeleteCallsOf implements meetings.Store.
func (s *Store) DeleteCallsOf(_ context.Context, userID uuid.UUID) error {
	defer s.lock()()
	s.dropCalls(func(c meetings.FollowedCall) bool { return c.UserID == userID })
	return nil
}

// DeleteCallsAt implements meetings.Store.
func (s *Store) DeleteCallsAt(_ context.Context, tool meetings.Tool) error {
	defer s.lock()()
	s.dropCalls(func(c meetings.FollowedCall) bool { return c.Tool == tool })
	return nil
}

// SystemAccountsAmong implements meetings.Store.
func (s *Store) SystemAccountsAmong(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	defer s.lock()()
	var out []uuid.UUID
	for _, id := range ids {
		posts := slices.ContainsFunc(slices.Collect(maps.Values(s.data().feeds)), func(f meetings.Feed) bool { return f.AccountID == id }) ||
			slices.ContainsFunc(slices.Collect(maps.Values(s.data().settings)), func(c meetings.CallSettings) bool { return c.AccountID == id })
		if posts {
			out = append(out, id)
		}
	}
	return out, nil
}
