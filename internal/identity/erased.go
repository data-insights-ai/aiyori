// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity

import (
	"context"
	"errors"
	"slices"
	"uuid"
)

// Erased reports whether u is an erased account: an erasure keeps a
// person's row without its address (records.Service.EraseAccount).
func (u User) Erased() bool { return u.Kind == KindPerson && u.Email == "" }

// ErasedAmong returns the ids of ids that are erased accounts, given the
// accounts identity knows of them (records.Service.AccountsOf): those it
// keeps erased and those it no longer knows. A module that kept an
// account's data for a legal hold finishes its erasure by them once the
// hold is released.
func ErasedAmong(ids []uuid.UUID, known []User) []uuid.UUID {
	return slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool {
		return slices.ContainsFunc(known, func(u User) bool { return u.ID == id && !u.Erased() })
	})
}

// Erasures tell which accounts are erased: a page of them by id, and
// which of some ids identity knows (records.Service is one).
type Erasures interface {
	ErasedAfter(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error)
	AccountsOf(ctx context.Context, ids []uuid.UUID) ([]User, error)
}

// ErrNoErasures is a sweep that cannot tell which accounts are erased: it
// refuses rather than keep their data unnoticed.
var ErrNoErasures = errors.New("identity: no answer on erased accounts (identity's records)")

// ErasedPage is how many ids an ErasedSweep reads and hands on at once
// when its Page is unset.
const ErasedPage = 1000

// ErasedSweep finishes the erasures a legal hold held back: a module that
// kept an erased person's data for a hold forgets it by this sweep once
// the hold is released. It reads identity's erased accounts a page at a
// time, so a sweep costs what the erasures cost, not what the module
// keeps.
type ErasedSweep struct {
	Erasures Erasures
	// Named lists, by id after the cursor, the accounts the module's rows
	// still name. Identity deletes an account's row for good only for an
	// erased demo visitor (identity.forget_demo_visitor); every other
	// erased account stays in its list. So only a Demo instance, whose
	// rows are few, also reads them for the ids identity no longer knows.
	Named func(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error)
	Demo  bool
	// Page is how many ids it reads at once; 0 is ErasedPage.
	Page int
}

// Forget hands forget each page of erased accounts, which forgets what no
// hold keeps of them and says how many rows; it returns the sum.
func (s ErasedSweep) Forget(ctx context.Context, forget func(ctx context.Context, erased []uuid.UUID) (int, error)) (int, error) {
	if s.Erasures == nil {
		return 0, ErrNoErasures
	}
	n, err := s.pages(ctx, s.Erasures.ErasedAfter, func(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) { return ids, nil }, forget)
	if err != nil || !s.Demo || s.Named == nil {
		return n, err
	}
	m, err := s.pages(ctx, s.Named, func(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
		known, err := s.Erasures.AccountsOf(ctx, ids)
		return ErasedAmong(ids, known), err
	}, forget)
	return n + m, err
}

// pages reads ids a page at a time from list and hands forget those
// erased says are erased accounts.
func (s ErasedSweep) pages(
	ctx context.Context, list func(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error),
	erased func(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error),
	forget func(ctx context.Context, erased []uuid.UUID) (int, error),
) (int, error) {
	size := s.Page
	if size <= 0 {
		size = ErasedPage
	}
	total := 0
	for after := (uuid.UUID{}); ; {
		page, err := list(ctx, after, size)
		if err != nil || len(page) == 0 {
			return total, err
		}
		gone, err := erased(ctx, page)
		if err != nil {
			return total, err
		}
		if len(gone) > 0 {
			n, err := forget(ctx, gone)
			total += n
			if err != nil {
				return total, err
			}
		}
		if len(page) < size {
			return total, nil
		}
		after = page[len(page)-1]
	}
}
