// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package signon

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
	"github.com/data-insights-ai/aiyori/internal/identity/waysin"
)

// signUp creates a member account for an unknown subject whose address
// the provider may sign up (signUpAddress), or claims the imported
// account of that address that was never used (claimable). Any other
// account of the address is refused, and every admin is told (refused):
// an address never links an account that has a way in or had one (docs/explanation/sign-on.md), even when the provider vouches for it, since the account may be
// a colleague's; an admin decides.
func (s *Service) signUp(ctx context.Context, p SignOnProvider, a arrival, outcome SignOnOutcome) (SignOnOutcome, error) {
	email, err := signUpAddress(p, a.SignOnAnswer)
	if err != nil {
		return outcome, err
	}
	user, err := accounts.NewPerson(s.kernel, email, a.Name, identity.RoleMember)
	if err != nil {
		return outcome, err
	}
	var claimed bool
	var held uuid.UUID
	notice := identity.Notice{Kind: identity.NoticeSignOnLinked, Name: p.Name}
	err = identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		existing, err := tx.UserByEmail(ctx, email)
		switch {
		case err == nil:
			held = existing.ID
			locked, err := s.claimable(ctx, tx, existing.ID)
			if err != nil {
				return err
			}
			user, claimed, held = locked, true, uuid.UUID{}
			// The sign-in that claims the account authenticated the person
			// just now; the notice tells the address of the import.
			notice.UserID = user.ID
			if err := s.kernel.Notify(ctx, tx, notice); err != nil {
				return err
			}
		case !errors.Is(err, identity.ErrNotFound):
			return fmt.Errorf("look up account: %w", err)
		default:
			if err := accounts.Insert(ctx, tx, user); err != nil {
				return err
			}
		}
		signedIn, err := s.linkAndSignIn(ctx, tx, user, a)
		outcome.SignedIn = &signedIn
		return err
	})
	if held != (uuid.UUID{}) && errors.Is(err, identity.ErrSignOnUnknown) && !s.kernel.Demo() {
		return outcome, errors.Join(err, s.refused(ctx, p, held, email))
	}
	if err != nil {
		return outcome, err
	}
	if claimed {
		by := identity.Principal{UserID: user.ID, SessionID: outcome.SignedIn.SessionID}
		s.kernel.Record(ctx, by, audit.SignOnAccountClaimed, identity.UserTarget(user.ID), map[string]string{"provider": p.ID.String(), "issuer": a.Issuer})
		s.kernel.Unsent(ctx, by, notice)
	}
	return outcome, nil
}

// refused mails every enabled admin (identity.NoticeSignOnRefused) that
// the provider vouched for an address an account holds and the sign-on
// was refused, so an admin decides: links the person's sign-on from that
// account, or frees the address. The refusal itself is audited as a
// failed sign-in.
//
// The admins are told at most once a day per account (Store.MarkSignOnRefused,
// in the transaction of their notices), so retries do not flood them. The
// transaction outlives the request: a client that goes away does not
// keep the admins from being told.
func (s *Service) refused(ctx context.Context, p SignOnProvider, account uuid.UUID, email string) error {
	ctx = context.WithoutCancel(ctx)
	now := s.now()
	var told []identity.Notice
	err := identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if first, err := tx.MarkSignOnRefused(ctx, account, now, now.Add(-24*time.Hour)); err != nil || !first {
			return err
		}
		admins, err := tx.EnabledWithRole(ctx, identity.RoleAdmin)
		if err != nil {
			return fmt.Errorf("list the admins: %w", err)
		}
		for _, admin := range admins {
			n := identity.Notice{UserID: admin, Kind: identity.NoticeSignOnRefused, Name: p.Name, Previous: email}
			if err := s.kernel.Notify(ctx, tx, n); err != nil {
				return err
			}
			told = append(told, n)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, n := range told {
		s.kernel.Unsent(ctx, identity.Principal{}, n)
	}
	return nil
}

// claimable is the account id, locked and read again, when a sign-on
// may take it over by its address: an enabled member's that an import
// marked (records.ImportPerson) and that has no passkey and no link at
// all, usable or not. The mark decides, not the missing ways in: a member
// whose passkeys "SSO only" removed or whose provider was deleted has
// none either, and an invitation recovers them (under "SSO only" accepted
// through a provider, invitations.ssoOnlyLimits), never their address, so
// no admin's provider takes an account over. The first session clears
// the mark (sessions.Start). An admin's account is never claimed. waysin.Of
// locks the account, as an invitation adding a passkey to it does, so of
// two racing the second finds the first one's way in. Demo personas have
// no way in either and are never claimed.
func (s *Service) claimable(ctx context.Context, tx Store, id uuid.UUID) (identity.User, error) {
	if s.kernel.Demo() {
		return identity.User{}, identity.ErrSignOnUnknown
	}
	passkeys, _, err := waysin.Of(ctx, tx, id)
	if err != nil {
		return identity.User{}, err
	}
	// Read again under the lock: a promotion or a disabling may have
	// committed since the account was found by its address.
	u, err := tx.UserByID(ctx, id)
	if err != nil {
		return identity.User{}, fmt.Errorf("look up account: %w", err)
	}
	links, err := tx.SignOnLinksOfUser(ctx, id)
	if err != nil {
		return identity.User{}, fmt.Errorf("list links: %w", err)
	}
	marked, err := tx.Claimable(ctx, id)
	if err != nil {
		return identity.User{}, fmt.Errorf("read the claim mark: %w", err)
	}
	if !marked || u.Kind != identity.KindPerson || u.Role != identity.RoleMember || u.Disabled || len(passkeys) > 0 || len(links) > 0 {
		return identity.User{}, identity.ErrSignOnUnknown
	}
	return u, nil
}
