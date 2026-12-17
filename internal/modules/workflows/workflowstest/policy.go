// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

import (
	"context"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// Policy implements workflows.Store.
func (s *Store) Policy(context.Context) (workflows.Policy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.policy == nil {
		return workflows.DefaultPolicy(), nil
	}
	p := *s.policy
	p.StepKinds = slices.Clone(p.StepKinds)
	return p, nil
}

// SetPolicy implements workflows.Store.
func (s *Store) SetPolicy(_ context.Context, p workflows.Policy, from int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := 0
	if s.policy != nil {
		at = s.policy.Version
	}
	if at != from {
		return workflows.ErrConflict
	}
	p.StepKinds = slices.Clone(p.StepKinds)
	s.policy = &p
	return nil
}

// unnameLimits takes an erased person's id off the policy and the
// channels' limits they set; the caller holds s.mu.
func (s *Store) unnameLimits(userID uuid.UUID) {
	if s.policy != nil && s.policy.UpdatedBy == userID {
		s.policy.UpdatedBy = uuid.UUID{}
	}
	for id, l := range s.channelLimits {
		if l.UpdatedBy == userID {
			l.UpdatedBy = uuid.UUID{}
			s.channelLimits[id] = l
		}
	}
}

// ChannelLimits implements workflows.Store.
func (s *Store) ChannelLimits(_ context.Context, channelID uuid.UUID) (workflows.ChannelLimits, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.channelLimits[channelID]
	if !ok {
		return workflows.ChannelLimits{ChannelID: channelID}, nil
	}
	return l, nil
}

// SetChannelLimits implements workflows.Store.
func (s *Store) SetChannelLimits(_ context.Context, l workflows.ChannelLimits, from int, ev workflows.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.channelLimits[l.ChannelID].Version != from {
		return workflows.ErrConflict
	}
	if s.channelLimits == nil {
		s.channelLimits = map[uuid.UUID]workflows.ChannelLimits{}
	}
	s.channelLimits[l.ChannelID] = l
	s.events = append(s.events, ev)
	return nil
}

// ChannelRetentions implements workflows.Store.
func (s *Store) ChannelRetentions(context.Context) (map[uuid.UUID]int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[uuid.UUID]int{}
	for id, l := range s.channelLimits {
		if l.RetentionDays > 0 {
			out[id] = l.RetentionDays
		}
	}
	return out, nil
}
