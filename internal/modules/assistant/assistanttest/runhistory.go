// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistanttest

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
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
func (r *Runs) ForgetRequester(ctx context.Context, requestedBy uuid.UUID, held sandbox.Holds) (int, int, error) {
	h, err := held(ctx)
	if err != nil {
		return 0, 0, err
	}
	forgot := r.forget(func(run runs.Run) bool { return run.RequestedBy == requestedBy && !keeps(h, run) }, -1)
	r.mu.Lock()
	defer r.mu.Unlock()
	kept := 0
	for _, run := range r.runs {
		if run.RequestedBy == requestedBy {
			kept++
		}
	}
	return forgot, kept, nil
}

// ForgetRequestersBefore implements assistant.RunHistory.
func (r *Runs) ForgetRequestersBefore(ctx context.Context, before time.Time, held sandbox.Holds, limit int) (int, error) {
	h, err := held(ctx)
	if err != nil {
		return 0, err
	}
	return r.forget(func(run runs.Run) bool {
		return run.StartedAt.Before(before) && run.RequestedBy != (uuid.UUID{}) && !keeps(h, run)
	}, limit), nil
}

// keeps says whether a legal hold keeps who asked for run: by its channel
// or its asker as custodian.
func keeps(h records.HeldScope, run runs.Run) bool {
	return (run.ChannelID != uuid.UUID{} && slices.Contains(h.Channels, run.ChannelID)) || slices.Contains(h.Custodians, run.RequestedBy)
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

// Requesters implements assistant.RunHistory.
func (r *Runs) Requesters(_ context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []uuid.UUID
	for _, run := range r.runs {
		if run.RequestedBy.Compare(after) > 0 && !slices.Contains(out, run.RequestedBy) {
			out = append(out, run.RequestedBy)
		}
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return out[:min(limit, len(out))], nil
}

// ForgetErased implements assistant.RunHistory.
func (r *Runs) ForgetErased(ctx context.Context, erased []uuid.UUID, held sandbox.Holds) (int, error) {
	h, err := held(ctx)
	if err != nil {
		return 0, err
	}
	return r.forget(func(run runs.Run) bool { return slices.Contains(erased, run.RequestedBy) && !keeps(h, run) }, -1), nil
}
