// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocationstest

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// OpenWithoutMembership implements invocations.Store.
func (s *Store) OpenWithoutMembership(_ context.Context, agent, channel uuid.UUID) ([]invocations.Invocation, error) {
	defer s.lock()()
	var out []invocations.Invocation
	for _, inv := range s.data().invocations {
		if inv.AgentID == agent && inv.ChannelID == channel && inv.Outcome == "" && !inv.Member {
			out = append(out, inv)
		}
	}
	return out, nil
}

// CloseInvocationOfReply implements invocations.Store.
func (s *Store) CloseInvocationOfReply(_ context.Context, reply uuid.UUID, outcome invocations.Outcome, at time.Time) (uuid.UUID, bool, error) {
	defer s.lock()()
	for i, inv := range s.data().invocations {
		if inv.ReplyID == reply && reply != (uuid.UUID{}) && inv.Outcome == "" {
			s.data().invocations[i].Outcome, s.data().invocations[i].ClosedAt = outcome, at
			return inv.ID, true, nil
		}
	}
	return uuid.UUID{}, false, nil
}

// Rules implements invocations.Store.
func (s *Store) Rules(_ context.Context, channel, agent uuid.UUID) (invocations.Rules, error) {
	defer s.lock()()
	d := s.data()
	r := invocations.Rules{
		Workspace:   d.workspace,
		SwitchedOff: slices.ContainsFunc(d.switches, func(sw invocations.Switch) bool { return sw.ChannelID == channel }),
	}
	for _, p := range d.policies {
		if p.ChannelID == channel && p.AgentID == agent {
			r.Policy = &p.Grant
		}
	}
	for _, c := range d.consents {
		if c.ChannelID == channel && c.AgentID == agent {
			r.Yeses = append(r.Yeses, invocations.YesOf(c))
		}
	}
	return r, nil
}

// SetMentionWithoutMembership turns the workspace's switch for mention
// without membership on or off, which an admin does (a later step).
func (s *Store) SetMentionWithoutMembership(on bool) {
	defer s.lock()()
	s.data().workspace = on
}

// Invocations are every invocation the store holds, oldest first.
func (s *Store) Invocations() []invocations.Invocation {
	defer s.lock()()
	return slices.Clone(s.data().invocations)
}

// EnvelopesOf implements invocations.Store.
func (s *Store) EnvelopesOf(_ context.Context, agents []uuid.UUID) ([]invocations.Envelope, error) {
	defer s.lock()()
	var out []invocations.Envelope
	for _, e := range s.data().envelopes {
		if slices.Contains(agents, e.AgentID) {
			out = append(out, e)
		}
	}
	return out, nil
}

// AddCost implements invocations.Store.
func (s *Store) AddCost(_ context.Context, reply uuid.UUID, cost float64) error {
	defer s.lock()()
	for i, inv := range s.data().invocations {
		if inv.ReplyID == reply && reply != (uuid.UUID{}) {
			sum := cost
			if inv.Cost != nil {
				sum += *inv.Cost
			}
			s.data().invocations[i].Cost = &sum
		}
	}
	return nil
}
