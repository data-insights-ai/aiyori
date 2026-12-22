// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocationstest

import (
	"cmp"
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// Workspace implements invocations.Store.
func (s *Store) Workspace(context.Context) (bool, error) {
	defer s.lock()()
	return s.data().workspace, nil
}

// SetWorkspace implements invocations.Store.
func (s *Store) SetWorkspace(_ context.Context, on bool, _ time.Time) error {
	defer s.lock()()
	s.data().workspace = on
	return nil
}

// SwitchedOff implements invocations.Store.
func (s *Store) SwitchedOff(_ context.Context, channel uuid.UUID) (bool, error) {
	defer s.lock()()
	return slices.ContainsFunc(s.data().switches, func(sw invocations.Switch) bool { return sw.ChannelID == channel }), nil
}

// TurnOff implements invocations.Store.
func (s *Store) TurnOff(_ context.Context, sw invocations.Switch) error {
	defer s.lock()()
	d := s.data()
	if !slices.ContainsFunc(d.switches, func(o invocations.Switch) bool { return o.ChannelID == sw.ChannelID }) {
		d.switches = append(d.switches, sw)
	}
	return nil
}

// TurnOn implements invocations.Store.
func (s *Store) TurnOn(_ context.Context, channel uuid.UUID) (bool, error) {
	defer s.lock()()
	d := s.data()
	n := len(d.switches)
	d.switches = slices.DeleteFunc(d.switches, func(sw invocations.Switch) bool { return sw.ChannelID == channel })
	return len(d.switches) < n, nil
}

// PutPolicy implements invocations.Store.
func (s *Store) PutPolicy(_ context.Context, p invocations.Policy) error {
	defer s.lock()()
	d := s.data()
	d.policies = slices.DeleteFunc(d.policies, func(o invocations.Policy) bool { return o.ChannelID == p.ChannelID && o.AgentID == p.AgentID })
	d.policies = append(d.policies, p)
	return nil
}

// RemovePolicy implements invocations.Store.
func (s *Store) RemovePolicy(_ context.Context, channel, agent uuid.UUID) (bool, error) {
	defer s.lock()()
	d := s.data()
	n := len(d.policies)
	d.policies = slices.DeleteFunc(d.policies, func(o invocations.Policy) bool { return o.ChannelID == channel && o.AgentID == agent })
	return len(d.policies) < n, nil
}

// PoliciesIn implements invocations.Store.
func (s *Store) PoliciesIn(_ context.Context, channel uuid.UUID) ([]invocations.Policy, error) {
	defer s.lock()()
	out := filter(s.data().policies, func(p invocations.Policy) bool { return p.ChannelID == channel })
	slices.SortFunc(out, func(a, b invocations.Policy) int {
		return cmp.Or(a.SetAt.Compare(b.SetAt), a.AgentID.Compare(b.AgentID))
	})
	return out, nil
}

// GiveYes implements invocations.Store.
func (s *Store) GiveYes(_ context.Context, c invocations.Consent) error {
	defer s.lock()()
	d := s.data()
	if !slices.ContainsFunc(d.consents, func(o invocations.Consent) bool {
		return o.ChannelID == c.ChannelID && o.AgentID == c.AgentID && o.MemberID == c.MemberID
	}) {
		c.ErasedAt = time.Time{}
		d.consents = append(d.consents, c)
	}
	return nil
}

// Withdraw implements invocations.Store.
func (s *Store) Withdraw(_ context.Context, channel, agent, member uuid.UUID) (bool, error) {
	defer s.lock()()
	d := s.data()
	n := len(d.consents)
	d.consents = slices.DeleteFunc(d.consents, func(c invocations.Consent) bool {
		return c.ChannelID == channel && c.AgentID == agent && c.MemberID == member && c.ErasedAt.IsZero()
	})
	return len(d.consents) < n, nil
}

// ConsentsIn implements invocations.Store.
func (s *Store) ConsentsIn(_ context.Context, channel uuid.UUID) ([]invocations.Consent, error) {
	defer s.lock()()
	out := filter(s.data().consents, func(c invocations.Consent) bool { return c.ChannelID == channel })
	slices.SortFunc(out, func(a, b invocations.Consent) int {
		return cmp.Or(a.SaidAt.Compare(b.SaidAt), a.AgentID.Compare(b.AgentID), a.MemberID.Compare(b.MemberID))
	})
	return out, nil
}

// NoticeOf implements invocations.Store.
func (s *Store) NoticeOf(_ context.Context, person, agent uuid.UUID) (invocations.Notice, bool, error) {
	defer s.lock()()
	for _, n := range s.data().notices {
		if n.PersonID == person && n.AgentID == agent {
			return n, true, nil
		}
	}
	return invocations.Notice{}, false, nil
}

// PutNotice implements invocations.Store.
func (s *Store) PutNotice(_ context.Context, n invocations.Notice) error {
	defer s.lock()()
	d := s.data()
	d.notices = slices.DeleteFunc(d.notices, func(o invocations.Notice) bool { return o.PersonID == n.PersonID && o.AgentID == n.AgentID })
	d.notices = append(d.notices, n)
	return nil
}

// PutOptIn implements invocations.Store.
func (s *Store) PutOptIn(_ context.Context, e invocations.Envelope) error {
	defer s.lock()()
	d := s.data()
	d.envelopes = slices.DeleteFunc(d.envelopes, func(o invocations.Envelope) bool { return o.AgentID == e.AgentID })
	d.envelopes = append(d.envelopes, kept(e))
	return nil
}

// kept is e as the database keeps it: without a choice of askers, the
// column's default.
func kept(e invocations.Envelope) invocations.Envelope {
	e.Askers = cmp.Or(e.Askers, invocations.AskersKept)
	return e
}

// OptOut implements invocations.Store.
func (s *Store) OptOut(_ context.Context, agent uuid.UUID) (bool, error) {
	defer s.lock()()
	d := s.data()
	n := len(d.envelopes)
	d.envelopes = slices.DeleteFunc(d.envelopes, func(o invocations.Envelope) bool { return o.AgentID == agent })
	return len(d.envelopes) < n, nil
}

// Log implements invocations.Store.
func (s *Store) Log(_ context.Context, f invocations.LogFilter, after uuid.UUID, limit int) ([]invocations.Invocation, error) {
	defer s.lock()()
	all := filter(s.data().invocations, func(i invocations.Invocation) bool {
		return (f.Agents == nil || slices.Contains(f.Agents, i.AgentID)) && (f.Channel == (uuid.UUID{}) || i.ChannelID == f.Channel)
	})
	newest := func(a, b invocations.Invocation) int {
		return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), b.ID.Compare(a.ID))
	}
	slices.SortFunc(all, newest)
	if after != (uuid.UUID{}) {
		i := slices.IndexFunc(s.data().invocations, func(i invocations.Invocation) bool { return i.ID == after })
		if i < 0 {
			return []invocations.Invocation{}, nil
		}
		cursor := s.data().invocations[i]
		all = slices.DeleteFunc(all, func(i invocations.Invocation) bool { return newest(cursor, i) >= 0 })
	}
	return all[:min(limit, len(all))], nil
}

// Busiest implements invocations.Store.
func (s *Store) Busiest(_ context.Context, uncapped []string, since time.Time, n int) (askers, channels []invocations.CapUsed, err error) {
	defer s.lock()()
	byAsker, byChannel := map[uuid.UUID]int{}, map[uuid.UUID]int{}
	for _, i := range s.data().invocations {
		if !i.CreatedAt.After(since) || slices.Contains(uncapped, string(i.Trigger)) {
			continue
		}
		if i.AskerID != (uuid.UUID{}) {
			byAsker[i.AskerID]++
		}
		byChannel[i.ChannelID]++
	}
	return busiest(byAsker, n), busiest(byChannel, n), nil
}

// busiest are the most used of counts, most first, at most n.
func busiest(counts map[uuid.UUID]int, n int) []invocations.CapUsed {
	out := make([]invocations.CapUsed, 0, len(counts))
	for id, used := range counts {
		out = append(out, invocations.CapUsed{ID: id, Used: used})
	}
	slices.SortFunc(out, func(a, b invocations.CapUsed) int { return cmp.Or(b.Used-a.Used, a.ID.Compare(b.ID)) })
	return out[:min(n, len(out))]
}
