// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package holds

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Custody is one hold that names a person as custodian, for their own
// export (GDPR Art. 15): the matter, its range and whether it is in force.
type Custody struct {
	HoldID     uuid.UUID
	Matter     string
	From, To   time.Time
	Since      time.Time
	ReleasedAt time.Time
}

// Custodies lists the holds that name the person. It checks no caller;
// compliance's export does.
func (s *Service) Custodies(ctx context.Context, person uuid.UUID) ([]Custody, error) {
	holds, err := s.p.Store.HoldsOfCustodian(ctx, person)
	out := make([]Custody, len(holds))
	for i, h := range holds {
		out[i] = Custody{HoldID: h.ID, Matter: h.Matter, From: h.From, To: h.To, Since: h.CreatedAt, ReleasedAt: h.ReleasedAt}
	}
	return out, err
}

// CustodianIn implements compliance.Hold: how many active holds name the
// person and keep the name and address they recorded of them, which their
// erasure names (GDPR Art. 17(3)(e)). Chat counts their messages and files.
func (s *Service) CustodianIn(ctx context.Context, person uuid.UUID) (int, error) {
	holds, err := s.p.Store.HoldsOfCustodian(ctx, person)
	n := 0
	for _, h := range holds {
		if h.Active() {
			n++
		}
	}
	return n, err
}

// ErasePerson erases what released holds recorded of the person and drops
// them as the one who changed a hold or the settings; an active hold
// keeps them as its custodian. It checks no caller. It runs once identity
// ended the account, which a release that runs meanwhile relies on
// (eraseGoneSince).
func (s *Service) ErasePerson(ctx context.Context, person uuid.UUID) error {
	return s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := tx.EraseCustodian(ctx, person); err != nil {
			return err
		}
		return tx.ForgetActor(ctx, person)
	})
}

// gone are the custodians of a hold who were erased while it kept them.
// The release reads it before its transaction and again after the commit
// (eraseGoneSince): an erasure that runs meanwhile does not take the
// holds lock, so only a read after the commit sees every one.
func (s *Service) gone(ctx context.Context, id uuid.UUID) ([]uuid.UUID, error) {
	h, err := s.p.Store.Hold(ctx, id)
	if err != nil {
		return nil, err
	}
	ids := h.Rule().Custodians
	accounts, err := s.p.Accounts.AccountsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(ids), func(person uuid.UUID) bool {
		return slices.ContainsFunc(accounts, func(u identity.User) bool { return u.ID == person && u.Email != "" })
	}), nil
}

// eraseGoneSince erases, after a release committed, the custodians erased
// since gone was read before it. Compliance's deletion ends the account
// in identity before it runs ErasePerson (compliance.Service.DeleteAccount,
// eraseRest), so an erasure whose ErasePerson ran before the release
// committed, and kept the custodian of the hold still active, shows here.
// A failure is the release's: the caller is told and may release again,
// which repeats this.
func (s *Service) eraseGoneSince(ctx context.Context, id uuid.UUID, gone []uuid.UUID) error {
	now, err := s.gone(ctx, id)
	if err != nil {
		return err
	}
	now = slices.DeleteFunc(now, func(person uuid.UUID) bool { return slices.Contains(gone, person) })
	if len(now) == 0 {
		return nil
	}
	return s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error { return eraseGone(ctx, tx, now) })
}

// eraseGone erases, as a hold is released, what it recorded of the gone
// custodians.
func eraseGone(ctx context.Context, tx Store, gone []uuid.UUID) error {
	for _, person := range gone {
		if err := tx.EraseCustodian(ctx, person); err != nil {
			return err
		}
	}
	return nil
}
