// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package sandbox

import (
	"context"
	"iter"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// RunHistory is what retention, a person's export and the deletion of
// their account need of the recorded runs; internal/modules/assistant/internal/postgres
// implements it (docs/adr/0016-retention-and-personal-data.md).
type RunHistory interface {
	// RunsByRequester lists the runs a person asked for older than the
	// cursor id, newest first.
	RunsByRequester(ctx context.Context, requestedBy, before uuid.UUID, limit int) ([]runs.Run, error)
	// ForgetRequester makes the person's runs name nobody and returns how
	// many.
	ForgetRequester(ctx context.Context, requestedBy uuid.UUID) (int, error)
	// ForgetRequestersBefore makes at most limit runs started before
	// before that still name someone name nobody, and returns how many.
	ForgetRequestersBefore(ctx context.Context, before time.Time, limit int) (int, error)
}

// runPage is how many runs RunsBy reads, and ForgetBefore changes, at once.
const runPage = 1000

// RunRecords answers for the runs once they are recorded: who asked for
// them stays as long as billing and invoices need it, and no longer than
// that person's account. A forgotten run keeps its sums (model, tokens,
// cost) and the nil id as who asked. Its methods check no caller; the
// asking module does.
type RunRecords struct{ history RunHistory }

// NewRunRecords builds them on the store.
func NewRunRecords(history RunHistory) *RunRecords { return &RunRecords{history: history} }

// RunsBy returns every run a person asked for, newest first, read a page
// at a time while the sequence is consumed, for their data export.
func (r *RunRecords) RunsBy(ctx context.Context, requestedBy uuid.UUID) iter.Seq2[runs.Run, error] {
	return func(yield func(runs.Run, error) bool) {
		for before := uuid.Max(); ; {
			page, err := r.history.RunsByRequester(ctx, requestedBy, before, runPage)
			if err != nil {
				yield(runs.Run{}, err)
				return
			}
			for _, run := range page {
				if !yield(run, nil) {
					return
				}
			}
			if len(page) < runPage {
				return
			}
			before = page[len(page)-1].ID
		}
	}
}

// Forget makes a deleted account's runs name nobody.
func (r *RunRecords) Forget(ctx context.Context, requestedBy uuid.UUID) error {
	_, err := r.history.ForgetRequester(ctx, requestedBy)
	return err
}

// ForgetBefore makes the runs started before before name nobody, a batch
// at a time, and returns how many.
func (r *RunRecords) ForgetBefore(ctx context.Context, before time.Time) (int, error) {
	total := 0
	for {
		n, err := r.history.ForgetRequestersBefore(ctx, before, runPage)
		total += n
		if err != nil || n < runPage {
			return total, err
		}
	}
}
