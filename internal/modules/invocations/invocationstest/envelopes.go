// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocationstest

import (
	"bytes"
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// HandleOf implements invocations.Store.
func (s *Store) HandleOf(_ context.Context, invocation uuid.UUID) (invocations.Handle, bool, error) {
	defer s.lock()()
	for _, h := range s.data().handles {
		if h.InvocationID == invocation {
			h.TokenHash = bytes.Clone(h.TokenHash)
			return h, true, nil
		}
	}
	return invocations.Handle{}, false, nil
}

// RetokenHandle implements invocations.Store.
func (s *Store) RetokenHandle(_ context.Context, invocation uuid.UUID, hash []byte) (bool, error) {
	defer s.lock()()
	d := s.data()
	for i, h := range d.handles {
		if h.InvocationID == invocation && h.EndedAt.IsZero() {
			d.handles[i].TokenHash = bytes.Clone(hash)
			return true, nil
		}
	}
	return false, nil
}

// Invocation implements invocations.Store.
func (s *Store) Invocation(_ context.Context, id uuid.UUID) (invocations.Invocation, error) {
	defer s.lock()()
	for _, inv := range s.data().invocations {
		if inv.ID == id {
			return inv, nil
		}
	}
	return invocations.Invocation{}, invocations.ErrNotFound
}

// OpenExternalOf implements invocations.Store.
func (s *Store) OpenExternalOf(_ context.Context, message uuid.UUID) ([]invocations.Invocation, error) {
	defer s.lock()()
	var out []invocations.Invocation
	for _, inv := range s.data().invocations {
		if inv.MessageID == message && message != (uuid.UUID{}) && inv.Outcome == "" && inv.Runtime == invocations.RuntimeExternal && !inv.Member {
			out = append(out, inv)
		}
	}
	slices.SortStableFunc(out, func(a, b invocations.Invocation) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out, nil
}

// CloseOpenExternal implements invocations.Store.
func (s *Store) CloseOpenExternal(_ context.Context, scope invocations.HandleScope, outcome invocations.Outcome, at time.Time) ([]uuid.UUID, error) {
	defer s.lock()()
	if scope.Empty() {
		return nil, nil
	}
	d := s.data()
	var closed []uuid.UUID
	for i, inv := range d.invocations {
		if inv.Outcome == "" && inv.Runtime == invocations.RuntimeExternal && !inv.Member && within(scope, inv) {
			d.invocations[i].Outcome, d.invocations[i].ClosedAt = outcome, at
			closed = append(closed, inv.ID)
		}
	}
	return closed, nil
}

// CloseLapsed implements invocations.Store.
func (s *Store) CloseLapsed(_ context.Context, at time.Time) ([]uuid.UUID, error) {
	defer s.lock()()
	d := s.data()
	var closed []uuid.UUID
	for i, inv := range d.invocations {
		if inv.Outcome != "" || inv.Runtime != invocations.RuntimeExternal || inv.Member {
			continue
		}
		h := slices.IndexFunc(d.handles, func(h invocations.Handle) bool { return h.InvocationID == inv.ID })
		if h >= 0 && (!d.handles[h].EndedAt.IsZero() || !d.handles[h].ExpiresAt.After(at)) {
			d.invocations[i].Outcome, d.invocations[i].ClosedAt = invocations.OutcomeTimedOut, at
			closed = append(closed, inv.ID)
		}
	}
	return closed, nil
}
