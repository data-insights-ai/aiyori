// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package sandbox

import (
	"context"
	"errors"
	"iter"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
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
	// Requesters lists up to limit of the accounts runs still name, by id
	// after the cursor.
	Requesters(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error)
	// ForgetErased makes the runs of erased accounts no hold keeps name
	// nobody, and returns how many.
	ForgetErased(ctx context.Context, erased []uuid.UUID, held Holds) (int, error)
}

// Holds reads what the legal holds in force keep by conversation and
// person (chat's records.Service.HeldScope), for the removals of runs
// and workspace files; the store reads it under chat's holds lock and
// refuses to remove without it.
type Holds func(ctx context.Context) (records.HeldScope, error)

// errNoIdentity is a sweep that cannot tell which accounts are erased.
var errNoIdentity = errors.New("assistant: no answer on erased accounts (identity's records)")

// runPage is how many runs RunsBy reads, and ForgetBefore changes, at once.
const runPage = 1000

// RunRecords answers for the runs once they are recorded: who asked for
// them stays as long as billing and invoices need it, and no longer than
// that person's account, unless a legal hold keeps it. A forgotten run
// keeps its sums (model, tokens, cost) and the nil id as who asked. Its
// methods check no caller; the asking module does.
type RunRecords struct {
	history  RunHistory
	held     Holds
	identity Identity
	// demo scans the requesters for accounts identity deleted (ForgetErased).
	demo bool
	// page is how many ids the sweep reads and clears at once.
	page int
}

// Identity tells which accounts are erased: a page of them by id, and
// which of some ids it knows; identity's records service is one.
type Identity interface {
	ErasedAfter(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error)
	AccountsOf(ctx context.Context, ids []uuid.UUID) ([]identity.User, error)
}

// NewRunRecords builds them on the store, keeping what held names; people
// tells the sweep which accounts are erased, and demo says identity
// deletes the accounts of erased demo visitors.
func NewRunRecords(history RunHistory, held Holds, people Identity, demo bool) *RunRecords {
	return &RunRecords{history: history, held: held, identity: people, demo: demo, page: runPage}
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
	_, kept, err := r.history.ForgetRequester(ctx, requestedBy, r.held)
	return kept, err
}

// ForgetBefore makes the runs started before before name nobody, but
// those a legal hold keeps, a batch at a time, and returns how many.
func (r *RunRecords) ForgetBefore(ctx context.Context, before time.Time) (int, error) {
	total := 0
	for {
		n, err := r.history.ForgetRequestersBefore(ctx, before, r.held, runPage)
		total += n
		if err != nil || n < runPage {
			return total, err
		}
	}
}

// ForgetErased finishes the erasures a legal hold held back: once no hold
// keeps them, the runs of erased accounts name nobody. It reads identity's
// erased accounts a page at a time and clears their runs by id, so a
// sweep costs what the erasures cost, not what the runs do, and returns
// how many runs it forgot.
func (r *RunRecords) ForgetErased(ctx context.Context) (int, error) {
	if r.identity == nil {
		return 0, errNoIdentity
	}
	n, err := r.forgetPages(ctx, r.identity.ErasedAfter, func(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) { return ids, nil })
	if err != nil || !r.demo {
		return n, err
	}
	// Identity deletes an account's row for good only for an erased demo
	// visitor (identity.forget_demo_visitor); every other erased account
	// stays in its list. So only a demo instance, whose runs are few, also
	// reads the requesters for the ids identity no longer knows.
	m, err := r.forgetPages(ctx, r.history.Requesters, r.erased)
	return n + m, err
}

// forgetPages reads ids a page at a time from list, and forgets the runs
// of those erased says are erased accounts.
func (r *RunRecords) forgetPages(
	ctx context.Context, list func(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error),
	erased func(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error),
) (int, error) {
	total := 0
	for after := (uuid.UUID{}); ; {
		page, err := list(ctx, after, r.page)
		if err != nil || len(page) == 0 {
			return total, err
		}
		gone, err := erased(ctx, page)
		if err != nil {
			return total, err
		}
		if len(gone) > 0 {
			n, err := r.history.ForgetErased(ctx, gone, r.held)
			total += n
			if err != nil {
				return total, err
			}
		}
		if len(page) < r.page {
			return total, nil
		}
		after = page[len(page)-1]
	}
}

// erased are the erased accounts of ids (identity.ErasedAmong).
func (r *RunRecords) erased(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	known, err := r.identity.AccountsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	return identity.ErasedAmong(ids, known), nil
}
