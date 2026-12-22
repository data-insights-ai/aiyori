// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compliancetest

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/compliance"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
)

type erasure struct {
	compliance.Erasure
	at      time.Time
	audited bool
}

type state struct {
	policy   *compliance.Policy
	channels map[uuid.UUID]int
	erasures map[uuid.UUID]erasure
	events   []compliance.Event
}

func (d state) clone() state {
	return state{policy: d.policy, channels: maps.Clone(d.channels), erasures: maps.Clone(d.erasures), events: slices.Clone(d.events)}
}

// Store is an in-memory compliance.Store; a transaction keeps its changes
// only when it succeeds.
type Store struct{ m *moduletest.Memory[state] }

// NewStore returns a store with the default policy.
func NewStore() *Store {
	return &Store{m: moduletest.NewMemory(state{channels: map[uuid.UUID]int{}, erasures: map[uuid.UUID]erasure{}}, state.clone)}
}

var _ compliance.Store = (*Store)(nil)

// errPolicy is the fake's answer to a policy the table's checks refuse.
var errPolicy = errors.New("compliancetest: a policy outside the table's checks")

// InTx implements compliance.Store.
func (s *Store) InTx(ctx context.Context, fn func(context.Context, compliance.Store) error) error {
	return s.m.Tx(func(m *moduletest.Memory[state]) error { return fn(ctx, &Store{m: m}) })
}

// Emit implements compliance.Store: in a transaction only.
func (s *Store) Emit(_ context.Context, e compliance.Event) error {
	if !s.m.InTx() {
		return moduletest.ErrOutsideTx
	}
	s.m.Data().events = append(s.m.Data().events, e)
	return nil
}

// Events returns the events committed so far, in order.
func (s *Store) Events() []compliance.Event {
	defer s.m.Lock()()
	return slices.Clone(s.m.Data().events)
}

// Policy implements compliance.Store.
func (s *Store) Policy(context.Context) (compliance.Policy, error) {
	defer s.m.Lock()()
	if p := s.m.Data().policy; p != nil {
		return *p, nil
	}
	return compliance.DefaultPolicy, nil
}

// SavePolicy implements compliance.Store: the table's checks hold.
func (s *Store) SavePolicy(_ context.Context, p compliance.Policy, _ time.Time) error {
	if p.MessageDays < 0 || p.MessageDays > 36500 || p.NotificationDays < 1 || p.NotificationDays > 3650 ||
		p.NotificationReadDays < 1 || p.NotificationReadDays > p.NotificationDays {
		return errPolicy
	}
	defer s.m.Lock()()
	s.m.Data().policy = &p
	return nil
}

// ChannelPolicies implements compliance.Store.
func (s *Store) ChannelPolicies(context.Context) ([]compliance.ChannelPolicy, error) {
	defer s.m.Lock()()
	channels := s.m.Data().channels
	var out []compliance.ChannelPolicy
	for _, id := range slices.SortedFunc(maps.Keys(channels), uuid.UUID.Compare) {
		out = append(out, compliance.ChannelPolicy{ChannelID: id, MessageDays: channels[id]})
	}
	return out, nil
}

// ChannelPolicy implements compliance.Store.
func (s *Store) ChannelPolicy(_ context.Context, channelID uuid.UUID) (compliance.ChannelPolicy, error) {
	defer s.m.Lock()()
	days, ok := s.m.Data().channels[channelID]
	if !ok {
		return compliance.ChannelPolicy{}, compliance.ErrNotFound
	}
	return compliance.ChannelPolicy{ChannelID: channelID, MessageDays: days}, nil
}

// SaveChannelPolicy implements compliance.Store.
func (s *Store) SaveChannelPolicy(_ context.Context, p compliance.ChannelPolicy, _ time.Time) error {
	if p.MessageDays < 0 || p.MessageDays > 36500 {
		return errPolicy
	}
	defer s.m.Lock()()
	if p.MessageDays == 0 {
		delete(s.m.Data().channels, p.ChannelID)
	} else {
		s.m.Data().channels[p.ChannelID] = p.MessageDays
	}
	return nil
}

// AddErasure implements compliance.Store: a second request renews who asked
// and when, until the deletion is audited.
func (s *Store) AddErasure(_ context.Context, e compliance.Erasure, at time.Time) error {
	defer s.m.Lock()()
	old, ok := s.m.Data().erasures[e.UserID]
	switch {
	case !ok:
		old = erasure{Erasure: e}
	case old.audited:
		return nil
	}
	old.at, old.RequestedBy, old.RequestedKey = at, e.RequestedBy, e.RequestedKey
	s.m.Data().erasures[e.UserID] = old
	return nil
}

// MarkAudited implements compliance.Store.
func (s *Store) MarkAudited(_ context.Context, userID uuid.UUID, _ time.Time) (compliance.Erasure, bool, error) {
	defer s.m.Lock()()
	e, ok := s.m.Data().erasures[userID]
	if !ok {
		return compliance.Erasure{}, false, compliance.ErrNotFound
	}
	if e.audited {
		return compliance.Erasure{}, false, nil
	}
	e.audited = true
	s.m.Data().erasures[userID] = e
	return compliance.Erasure{UserID: userID, RequestedAt: e.at, RequestedBy: e.RequestedBy, RequestedKey: e.RequestedKey}, true, nil
}

// DropErasure implements compliance.Store.
func (s *Store) DropErasure(_ context.Context, userID uuid.UUID, requestedAt time.Time) (bool, error) {
	defer s.m.Lock()()
	e, ok := s.m.Data().erasures[userID]
	if !ok || !e.at.Equal(requestedAt) {
		return false, nil
	}
	delete(s.m.Data().erasures, userID)
	return true, nil
}

// PendingErasures implements compliance.Store.
func (s *Store) PendingErasures(context.Context) ([]compliance.Erasure, error) {
	defer s.m.Lock()()
	all := slices.SortedFunc(maps.Values(s.m.Data().erasures), func(a, b erasure) int {
		return cmp.Or(a.at.Compare(b.at), a.UserID.Compare(b.UserID))
	})
	out := make([]compliance.Erasure, len(all))
	for i, e := range all {
		out[i] = e.Erasure
		out[i].RequestedAt = e.at
	}
	return out, nil
}

// FinishErasure implements compliance.Store.
func (s *Store) FinishErasure(_ context.Context, userID uuid.UUID) error {
	defer s.m.Lock()()
	delete(s.m.Data().erasures, userID)
	return nil
}
