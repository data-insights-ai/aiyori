// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocationstest

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// ErrNoInvocation refuses a handle of an invocation the store does not
// have, as the table's foreign key does.
var ErrNoInvocation = errors.New("invocationstest: no such invocation")

// CloseInvocation implements invocations.Store.
func (s *Store) CloseInvocation(_ context.Context, id uuid.UUID, outcome invocations.Outcome, at time.Time) (bool, error) {
	defer s.lock()()
	for i, inv := range s.data().invocations {
		if inv.ID == id && inv.Outcome == "" {
			s.data().invocations[i].Outcome, s.data().invocations[i].ClosedAt = outcome, at
			return true, nil
		}
	}
	return false, nil
}

// CloseOpenOf implements invocations.Store.
func (s *Store) CloseOpenOf(_ context.Context, agent uuid.UUID, outcome invocations.Outcome, at time.Time) (int, error) {
	defer s.lock()()
	n := 0
	for i, inv := range s.data().invocations {
		if inv.AgentID == agent && inv.Outcome == "" {
			s.data().invocations[i].Outcome, s.data().invocations[i].ClosedAt = outcome, at
			n++
		}
	}
	return n, nil
}

// OpenHops implements invocations.Store.
func (s *Store) OpenHops(_ context.Context, agent, channel uuid.UUID) ([]int, error) {
	defer s.lock()()
	hops := []int{}
	for _, inv := range s.data().invocations {
		if inv.AgentID == agent && inv.ChannelID == channel && inv.Outcome == "" {
			hops = append(hops, inv.Hops)
		}
	}
	return hops, nil
}

// IssueHandle implements invocations.Store.
func (s *Store) IssueHandle(_ context.Context, h invocations.Handle) error {
	defer s.lock()()
	d := s.data()
	if !slices.ContainsFunc(d.invocations, func(i invocations.Invocation) bool { return i.ID == h.InvocationID }) {
		return ErrNoInvocation
	}
	if slices.ContainsFunc(d.handles, func(o invocations.Handle) bool {
		return o.InvocationID == h.InvocationID || bytes.Equal(o.TokenHash, h.TokenHash)
	}) {
		return ErrDuplicate
	}
	h.TokenHash, h.EndedAt, h.EndReason = bytes.Clone(h.TokenHash), time.Time{}, ""
	d.handles = append(d.handles, h)
	return nil
}

// HandleByHash implements invocations.Store.
func (s *Store) HandleByHash(_ context.Context, hash []byte) (invocations.Handle, invocations.Invocation, error) {
	defer s.lock()()
	d := s.data()
	at := slices.IndexFunc(d.handles, func(h invocations.Handle) bool { return bytes.Equal(h.TokenHash, hash) })
	if at < 0 {
		return invocations.Handle{}, invocations.Invocation{}, invocations.ErrNotFound
	}
	h := d.handles[at]
	i := slices.IndexFunc(d.invocations, func(inv invocations.Invocation) bool { return inv.ID == h.InvocationID })
	return h, d.invocations[i], nil
}

// EndHandles implements invocations.Store.
func (s *Store) EndHandles(_ context.Context, scope invocations.HandleScope, reason invocations.EndReason, at time.Time) (int, error) {
	defer s.lock()()
	if scope.Empty() {
		return 0, nil
	}
	d := s.data()
	n := 0
	for i, h := range d.handles {
		inv := d.invocations[slices.IndexFunc(d.invocations, func(inv invocations.Invocation) bool { return inv.ID == h.InvocationID })]
		if h.EndedAt.IsZero() && within(scope, inv) {
			d.handles[i].EndedAt, d.handles[i].EndReason = at, reason
			n++
		}
	}
	return n, nil
}

// within reports whether scope names inv: every id it sets matches.
func within(scope invocations.HandleScope, inv invocations.Invocation) bool {
	for _, c := range []struct{ want, got uuid.UUID }{
		{scope.Invocation, inv.ID}, {scope.Message, inv.MessageID}, {scope.Agent, inv.AgentID},
		{scope.Channel, inv.ChannelID}, {scope.Asker, inv.AskerID},
	} {
		if c.want != (uuid.UUID{}) && c.want != c.got {
			return false
		}
	}
	return true
}
