// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package sandbox

import (
	"context"
	"errors"
	"iter"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// RunHistory is what retention, a person's export and the deletion of
// their account need of the recorded runs; internal/modules/assistant/internal/postgres
// implements it (docs/adr/0016-retention-and-personal-data.md). Who asked
// for a run stays while a legal hold keeps it, by its channel or its
// asker as custodian (docs/adr/0023-legal-hold-and-ediscovery.md): the
// store reads held under chat's holds lock, in the transaction that
// forgets.
type RunHistory interface {
	// RunsByRequester lists the runs a person asked for older than the
	// cursor id, newest first.
	RunsByRequester(ctx context.Context, requestedBy, before uuid.UUID, limit int) ([]runs.Run, error)
	// ForgetRequester makes the person's runs no hold keeps name nobody
	// and returns how many it forgot and how many a hold keeps.
	ForgetRequester(ctx context.Context, requestedBy uuid.UUID, held Holds) (forgot, kept int, err error)
	// ForgetRequestersBefore makes at most limit runs started before
	// before that still name someone and no hold keeps name nobody, and
	// returns how many.
	ForgetRequestersBefore(ctx context.Context, before time.Time, held Holds, limit int) (int, error)
}

// Holds reads what the legal holds in force keep by conversation and
// person (chat's records.Service.HeldScope).
type Holds func(ctx context.Context) (records.HeldScope, error)

// errNoHolds refuses to forget when the holds cannot be read: what a hold
// keeps must never go.
var errNoHolds = errors.New("assistant: the legal holds are not wired; the runs keep who asked")

// runPage is how many runs RunsBy reads, and ForgetBefore changes, at once.
const runPage = 1000

// RunRecords answers for the runs once they are recorded: who asked for
// them stays as long as billing and invoices need it, and no longer than
// that person's account, unless a legal hold keeps it. A forgotten run
// keeps its sums (model, tokens, cost) and the nil id as who asked. Its
// methods check no caller; the asking module does.
type RunRecords struct {
	history RunHistory
	held    Holds
}

// NewRunRecords builds them on the store, keeping what held names.
func NewRunRecords(history RunHistory, held Holds) *RunRecords {
	return &RunRecords{history: history, held: held}
}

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

// Forget makes a deleted account's runs name nobody, but those a legal
// hold keeps, and returns how many it kept (GDPR Art. 17(3)(e)).
func (r *RunRecords) Forget(ctx context.Context, requestedBy uuid.UUID) (int, error) {
	if r.held == nil {
		return 0, errNoHolds
	}
	_, kept, err := r.history.ForgetRequester(ctx, requestedBy, r.held)
	return kept, err
}

// ForgetBefore makes the runs started before before name nobody, but
// those a legal hold keeps, a batch at a time, and returns how many.
func (r *RunRecords) ForgetBefore(ctx context.Context, before time.Time) (int, error) {
	if r.held == nil {
		return 0, errNoHolds
	}
	total := 0
	for {
		n, err := r.history.ForgetRequestersBefore(ctx, before, r.held, runPage)
		total += n
		if err != nil || n < runPage {
			return total, err
		}
	}
}
