// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

import (
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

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
