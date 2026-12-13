// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package people

import (
	"context"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/imports"
)

// suggestable is an account a person may be preselected for: an enabled
// member's. An admin's or a disabled one is only ever chosen by an admin.
func suggestable(u identity.User) bool {
	return u.Role == identity.RoleMember && !u.Disabled
}

// Recheck implements imports.Mapping: under the run's lock, so no mapping
// or start comes between, each person preselected for an account that is
// no longer suggestable is skipped, with the account as an address hint
// while a person may still go to it, and the admins are told. Identity
// answers in the run's transaction (ctx).
func (s *Service) Recheck(ctx context.Context, runID uuid.UUID) (int, error) {
	n := 0
	err := s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if _, err := tx.RunForUpdate(ctx, runID); err != nil {
			return err
		}
		ids, err := tx.SuggestedAccounts(ctx, runID)
		if err != nil || len(ids) == 0 {
			return err
		}
		users, err := s.accounts.ImportTargetsOf(ctx, ids)
		if err != nil {
			return err
		}
		withdrawn, hinted := unsuggestable(ids, users)
		if len(withdrawn) == 0 {
			return nil
		}
		if n, err = tx.Withdraw(ctx, runID, withdrawn, hinted); err != nil || n == 0 {
			return err
		}
		return tx.Updated(ctx, runID)
	})
	return n, err
}

// unsuggestable are those of ids no longer suggestable among users, and
// of them those a person may still go to, as an address hint.
func unsuggestable(ids []uuid.UUID, users []identity.User) (withdrawn, hinted []uuid.UUID) {
	for _, id := range ids {
		switch i := slices.IndexFunc(users, func(u identity.User) bool { return u.ID == id }); {
		case i < 0:
			withdrawn = append(withdrawn, id)
		case !suggestable(users[i]):
			withdrawn, hinted = append(withdrawn, id), append(hinted, id)
		}
	}
	return withdrawn, hinted
}

// Choice implements imports.Mapping: an account is checked again when the
// person goes to it, unless they are kept. One an admin chose must still be one a person may go
// to (ErrTargetGone); one preselected must still be suggestable, else the
// run's suggestions are checked again and ErrConfirm stops the run.
func (s *Service) Choice(ctx context.Context, runID uuid.UUID, username string) (imports.Choice, error) {
	found, err := s.store.PeopleNamed(ctx, runID, []string{username})
	if err != nil {
		return imports.Choice{}, err
	}
	p, ok := found[username]
	if !ok {
		return imports.Choice{}, imports.ErrNotFound
	}
	if p.Action != imports.ActionAccount || p.Kept {
		return p.Choice, nil // a kept person went there already
	}
	users, err := s.accounts.ImportTargetsOf(ctx, []uuid.UUID{p.AccountID})
	if err != nil {
		return imports.Choice{}, err
	}
	switch {
	case p.Suggested && !p.Kept && (len(users) == 0 || !suggestable(users[0])):
		if _, err := s.Recheck(ctx, runID); err != nil {
			return imports.Choice{}, err
		}
		return imports.Choice{}, imports.ErrConfirm
	case len(users) == 0:
		return imports.Choice{}, imports.ErrTargetGone
	}
	return p.Choice, nil
}

// Imported implements imports.Mapping: the person is kept, so no mapping
// changes where they went.
func (s *Service) Imported(ctx context.Context, runID uuid.UUID, username string) error {
	return s.store.KeepPerson(ctx, runID, username)
}

// MayOwn implements imports.Mapping: whether the person may own the
// channels the archive says they own. A new account may; an existing one
// only when an admin chose it, never on a suggestion alone (a match by
// address), which would hand an existing account a channel unasked.
func (s *Service) MayOwn(ctx context.Context, runID uuid.UUID, username string) (bool, error) {
	found, err := s.store.PeopleNamed(ctx, runID, []string{username})
	if err != nil {
		return false, err
	}
	p, ok := found[username]
	return !ok || p.Action == imports.ActionNew || p.Action == imports.ActionAccount && !p.Suggested, nil
}
