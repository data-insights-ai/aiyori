// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"
	"time"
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
		return workflows.ErrStale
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
		return workflows.ErrStale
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

// policy: the default until one is set, the first only from version 0,
// a later one only from the version stored, every field kept, no step
// kinds apart from every kind; erasing the admin who set it unnames it.
func policy(t *testing.T, s workflows.Store) {
	got, err := s.Policy(t.Context())
	if err != nil || got.Version != 0 || got.Creators != workflows.CreatorsManagers || got.StepKinds != nil || got.Limits != workflows.DefaultLimits ||
		!got.PersonWorkflows || got.WorkflowsPerPerson != workflows.DefaultWorkflowsPerPerson {
		t.Fatalf("default %+v, %v", got, err)
	}
	admin := uuid.NewV7()
	at := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	first := workflows.Policy{
		Version: 1, Creators: workflows.CreatorsAdmins, StepKinds: []string{"post", "wait"},
		Limits: workflows.Limits{WorkflowsPerChannel: 7, RunsPerHour: 60, RunsAtOnce: 2, FailuresBeforePause: 3, RunDepth: 0,
			StepsPerDefinition: 40, BranchesPerParallel: 3, MinIntervalMinutes: 15, DataPerRun: 4096},
		RetentionDays: 30, UpdatedBy: admin, UpdatedAt: at, PersonWorkflows: false, WorkflowsPerPerson: 7,
	}
	second := first
	second.Version, second.StepKinds, second.Creators, second.UpdatedAt = 2, nil, workflows.CreatorsManagers, at.Add(time.Hour)
	second.PersonWorkflows, second.WorkflowsPerPerson = true, 12
	none := second
	none.Version, none.StepKinds = 3, []string{}
	for _, c := range []struct {
		name     string
		p        workflows.Policy
		from     int
		conflict bool
	}{
		{"the first from version 1", first, 1, true},
		{"the first", first, 0, false},
		{"a second from version 0", first, 0, true},
		{"from a version not stored", second, 2, true},
		{"every kind", second, 1, false},
		{"no kind", none, 2, false},
	} {
		err := s.SetPolicy(t.Context(), c.p, c.from)
		if c.conflict != errors.Is(err, workflows.ErrStale) || !c.conflict && err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if c.conflict {
			continue
		}
		got, err := s.Policy(t.Context())
		if err != nil || !samePolicy(got, c.p) {
			t.Errorf("%s: stored %+v, %v; want %+v", c.name, got, err, c.p)
		}
	}
	unnamed(t, s, admin, none)
}

// unnamed: erasing the admin who set the policy takes their id off it.
func unnamed(t *testing.T, s workflows.Store, admin uuid.UUID, stored workflows.Policy) {
	_, _, err := s.ErasePerson(t.Context(), admin, stored.UpdatedAt.Add(time.Hour), NoHolds)
	if err != nil {
		t.Fatal(err)
	}
	stored.UpdatedBy = uuid.UUID{}
	got, err := s.Policy(t.Context())
	if err != nil || !samePolicy(got, stored) {
		t.Errorf("after erasing its admin %+v, %v; want %+v", got, err, stored)
	}
}

func samePolicy(a, b workflows.Policy) bool {
	return a.Version == b.Version && a.Creators == b.Creators && slices.Equal(a.StepKinds, b.StepKinds) &&
		(a.StepKinds == nil) == (b.StepKinds == nil) && a.Limits == b.Limits && a.RetentionDays == b.RetentionDays &&
		a.UpdatedBy == b.UpdatedBy && a.UpdatedAt.Equal(b.UpdatedAt) && a.PersonWorkflows == b.PersonWorkflows &&
		a.WorkflowsPerPerson == b.WorkflowsPerPerson
}

// channelLimits: none until set, the first only from version 0, a later
// one only from the version stored, a value left out stays unset (0 a
// value of its own), the periods listed by channel, and erasing who set
// them takes their id off.
func channelLimits(t *testing.T, s workflows.Store, at time.Time) {
	channel, owner := uuid.NewV7(), uuid.NewV7()
	got, err := s.ChannelLimits(t.Context(), channel)
	if err != nil || got.Version != 0 || got.ChannelID != channel || got.Values != (workflows.ChannelValues{}) {
		t.Fatalf("before any: %+v, %v", got, err)
	}
	first := workflows.ChannelLimits{
		ChannelID: channel, Version: 1, Values: workflows.ChannelValues{RunsPerHour: new(60), RunDepth: new(0)},
		RetentionDays: 7, UpdatedBy: owner, UpdatedAt: at,
	}
	second := first
	second.Version, second.Values, second.RetentionDays = 2, workflows.ChannelValues{MinIntervalMinutes: new(30)}, 0
	for _, c := range []struct {
		name string
		l    workflows.ChannelLimits
		from int
		ok   bool
	}{
		{"the first from a version stored", first, 1, false},
		{"the first", first, 0, true},
		{"again from version 0", first, 0, false},
		{"a later one", second, 1, true},
		{"from a version no longer stored", second, 1, false},
	} {
		err := s.SetChannelLimits(t.Context(), c.l, c.from, workflows.Event{ChannelID: channel})
		if c.ok != (err == nil) || (!c.ok && !errors.Is(err, workflows.ErrStale)) {
			t.Fatalf("%s: %v", c.name, err)
		}
		if c.ok {
			storedLimits(t, s, c.name, c.l)
		}
	}
	_, _, err = s.ErasePerson(t.Context(), owner, at.Add(time.Hour), NoHolds)
	if err != nil {
		t.Fatal(err)
	}
	got, err = s.ChannelLimits(t.Context(), channel)
	if err != nil || got.UpdatedBy != (uuid.UUID{}) || got.Version != 2 {
		t.Errorf("after erasing who set them: %+v, %v", got, err)
	}
}

// storedLimits checks that s reads l back, and lists its period.
func storedLimits(t *testing.T, s workflows.Store, name string, l workflows.ChannelLimits) {
	t.Helper()
	got, err := s.ChannelLimits(t.Context(), l.ChannelID)
	if err != nil || !sameChannelLimits(got, l) {
		t.Errorf("%s: read %+v, %v; want %+v", name, got, err, l)
	}
	retentions, err := s.ChannelRetentions(t.Context())
	if err != nil || retentions[l.ChannelID] != l.RetentionDays {
		t.Errorf("%s: periods %v, %v; want %d", name, retentions, err, l.RetentionDays)
	}
}

func sameChannelLimits(a, b workflows.ChannelLimits) bool {
	return a.ChannelID == b.ChannelID && a.Version == b.Version && a.RetentionDays == b.RetentionDays &&
		maps.Equal(valuesOf(a.Values), valuesOf(b.Values)) && a.UpdatedBy == b.UpdatedBy && a.UpdatedAt.Equal(b.UpdatedAt)
}

// valuesOf lists the values a channel set, by their place.
func valuesOf(v workflows.ChannelValues) map[int]int {
	out := map[int]int{}
	for i, p := range []*int{v.WorkflowsPerChannel, v.RunsPerHour, v.RunsAtOnce, v.FailuresBeforePause, v.RunDepth,
		v.StepsPerDefinition, v.BranchesPerParallel, v.MinIntervalMinutes, v.DataPerRun} {
		if p != nil {
			out[i] = *p
		}
	}
	return out
}
