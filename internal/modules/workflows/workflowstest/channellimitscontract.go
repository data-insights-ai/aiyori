// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

import (
	"errors"
	"maps"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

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
