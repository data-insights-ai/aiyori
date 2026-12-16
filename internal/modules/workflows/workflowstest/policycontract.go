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
// a later one only from the version stored, every field kept; erasing
// the admin who set it unnames it.
func policy(t *testing.T, s workflows.Store) {
	got, err := s.Policy(t.Context())
	if err != nil || got.Version != 0 || got.Creators != workflows.CreatorsManagers || got.StepKinds != nil || got.Limits != workflows.DefaultLimits {
		t.Fatalf("default %+v, %v", got, err)
	}
	admin := uuid.NewV7()
	at := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	first := workflows.Policy{
		Version: 1, Creators: workflows.CreatorsAdmins, StepKinds: []string{"post", "wait"},
		Limits:        workflows.Limits{WorkflowsPerChannel: 7, RunsPerHour: 60, RunsAtOnce: 2, FailuresBeforePause: 3, RunDepth: 0},
		RetentionDays: 30, UpdatedBy: admin, UpdatedAt: at,
	}
	if err := s.SetPolicy(t.Context(), first, 1); !errors.Is(err, workflows.ErrConflict) {
		t.Errorf("the first from version 1: %v", err)
	}
	if err := s.SetPolicy(t.Context(), first, 0); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPolicy(t.Context(), first, 0); !errors.Is(err, workflows.ErrConflict) {
		t.Errorf("a second from version 0: %v", err)
	}
	if got, err := s.Policy(t.Context()); err != nil || !samePolicy(got, first) {
		t.Errorf("stored %+v, %v; want %+v", got, err, first)
	}
	next := first
	next.Version, next.StepKinds, next.Creators, next.UpdatedAt = 2, nil, workflows.CreatorsManagers, at.Add(time.Hour)
	if err := s.SetPolicy(t.Context(), next, 2); !errors.Is(err, workflows.ErrConflict) {
		t.Errorf("from a version not stored: %v", err)
	}
	if err := s.SetPolicy(t.Context(), next, 1); err != nil {
		t.Fatal(err)
	}
	unnamed(t, s, admin, next)
}

// unnamed: erasing the admin who set the policy takes their id off it.
func unnamed(t *testing.T, s workflows.Store, admin uuid.UUID, next workflows.Policy) {
	if _, err := s.ErasePerson(t.Context(), admin, next.UpdatedAt.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	next.UpdatedBy = uuid.UUID{}
	if got, err := s.Policy(t.Context()); err != nil || !samePolicy(got, next) {
		t.Errorf("after erasing its admin %+v, %v; want %+v", got, err, next)
	}
}

func samePolicy(a, b workflows.Policy) bool {
	return a.Version == b.Version && a.Creators == b.Creators && slices.Equal(a.StepKinds, b.StepKinds) &&
		(a.StepKinds == nil) == (b.StepKinds == nil) && a.Limits == b.Limits && a.RetentionDays == b.RetentionDays &&
		a.UpdatedBy == b.UpdatedBy && a.UpdatedAt.Equal(b.UpdatedAt)
}
