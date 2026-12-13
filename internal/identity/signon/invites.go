// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package signon

import (
	"context"
	"errors"
	"fmt"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/emergency"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
)

// InviteSignOn is what the join page offers for an invitation: the
// enabled providers and whether a passkey may accept it.
type InviteSignOn struct {
	// Providers are by id and name only.
	Providers []SignOnProvider
	Passkey   bool
}

// InviteSignOnOf is InviteSignOn for the invitation of token, for anyone
// who holds the token: the token is the credential, as for a
// registration. Under "SSO only" a passkey accepts only a guest's
// invitation or an emergency account's (emergency.PasskeysAllowed).
func (s *Service) InviteSignOnOf(ctx context.Context, token string) (InviteSignOn, error) {
	invite, err := invitations.Usable(ctx, s.kernel, token)
	if err != nil {
		return InviteSignOn{}, err
	}
	public, err := s.PublicSignOn(ctx)
	if err != nil {
		return InviteSignOn{}, err
	}
	out := InviteSignOn{Providers: public.Providers}
	account, err := invitedAccount(ctx, s.store, invite)
	switch {
	case err != nil:
		return InviteSignOn{}, err
	case !public.SSOOnly, invite.Role == identity.RoleGuest:
		out.Passkey = true
	case account != nil:
		out.Passkey = emergency.PasskeysAllowed(ctx, s.store, account.ID, account.Role) == nil
	}
	return out, nil
}

// invitedAccount is the account of the invitation's address, nil for none.
func invitedAccount(ctx context.Context, store identity.Store, invite identity.Invite) (*identity.User, error) {
	u, err := store.UserByEmail(ctx, invite.Email)
	switch {
	case errors.Is(err, identity.ErrNotFound):
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("look up account: %w", err)
	}
	return &u, nil
}

// inviteVouched refuses, in tx, a sign-on that accepts invite for another
// address than the invitation's. An invitation to an existing account (a
// recovery, an admin's or the operator's), and under "SSO only" every
// invitation, links the provider's account only when the answer vouches
// for exactly the invited address, as the provider's kind requires
// (vouches): the link then belongs to the person who holds that address
// at the provider, not to whatever account the link was opened with. A
// new person's invitation outside "SSO only" takes the provider's account
// as it comes, as the invitation names who joins.
func inviteVouched(ctx context.Context, tx Store, invite identity.Invite, p SignOnProvider, a SignOnAnswer) error {
	rules, err := tx.SignOnRules(ctx)
	if err != nil {
		return fmt.Errorf("read the rules: %w", err)
	}
	account, err := invitedAccount(ctx, tx, invite)
	if err != nil || account == nil && !rules.SSOOnly {
		return err
	}
	email, err := identity.NormalizeEmail(a.Email)
	if err != nil || email != invite.Email {
		return identity.ErrSignOnOtherAddress
	}
	if !vouches(p, a, email) {
		return identity.ErrSignOnUnverified
	}
	return nil
}
