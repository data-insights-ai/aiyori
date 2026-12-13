// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistanttest

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// RunsByRequester implements assistant.RunHistory.
func (r *Runs) RunsByRequester(_ context.Context, requestedBy, before uuid.UUID, limit int) ([]runs.Run, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []runs.Run
	for _, run := range r.runs {
		if run.RequestedBy == requestedBy && run.ID.Compare(before) < 0 {
			out = append(out, run)
		}
	}
	slices.SortFunc(out, func(a, b runs.Run) int { return b.ID.Compare(a.ID) })
	return out[:min(limit, len(out))], nil
}

// ForgetRequester implements assistant.RunHistory.
func (r *Runs) ForgetRequester(_ context.Context, requestedBy uuid.UUID) (int, error) {
	return r.forget(func(run runs.Run) bool { return run.RequestedBy == requestedBy }, -1), nil
}

// ForgetRequestersBefore implements assistant.RunHistory.
func (r *Runs) ForgetRequestersBefore(_ context.Context, before time.Time, limit int) (int, error) {
	return r.forget(func(run runs.Run) bool {
		return run.StartedAt.Before(before) && run.RequestedBy != (uuid.UUID{})
	}, limit), nil
}

// forget clears who asked on at most limit (all for -1) runs that match.
func (r *Runs) forget(match func(runs.Run) bool, limit int) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for id, run := range r.runs {
		if n != limit && match(run) {
			run.RequestedBy = uuid.UUID{}
			r.runs[id] = run
			n++
		}
	}
	return n
}
