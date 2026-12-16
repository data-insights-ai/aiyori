// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// Two admins who change the policy from the same version at once: the
// second waits for the first's transaction, then finds the version gone
// and stores nothing, for the first policy as for a later one.
func TestTwoPolicyChangesOfOneVersionKeepTheFirst(t *testing.T) {
	for _, c := range []struct {
		name    string
		from    int
		held    string
		prepare bool
	}{
		{"the first policy", 0, `INSERT INTO workflows.policy (version, creators, workflows_per_channel, runs_per_hour, runs_at_once,
			failures_before_pause, run_depth, retention_days, updated_at) VALUES (1, 'admins', 50, 120, 10, 5, 3, 0, now())`, false},
		{"a later policy", 1, `UPDATE workflows.policy SET version = 2, creators = 'admins' WHERE version = 1`, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			pool, store := open(t)
			p := workflows.DefaultPolicy()
			p.UpdatedBy, p.UpdatedAt = uuid.NewV7(), time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
			if c.prepare {
				p.Version = 1
				if err := store.SetPolicy(t.Context(), p, 0); err != nil {
					t.Fatal(err)
				}
			}
			other := hold(t, pool)
			if _, err := other.Exec(t.Context(), c.held); err != nil {
				t.Fatal(err)
			}
			p.Version, p.RetentionDays = c.from+1, 9
			var err error
			waitFor(t, pool, other, func() { err = store.SetPolicy(context.Background(), p, c.from) })
			if !errors.Is(err, workflows.ErrConflict) {
				t.Errorf("the second change: %v; want a conflict", err)
			}
			got, err := store.Policy(t.Context())
			if err != nil || got.Creators != workflows.CreatorsAdmins || got.RetentionDays != 0 {
				t.Errorf("stored %+v, %v; want the first change", got, err)
			}
		})
	}
}
