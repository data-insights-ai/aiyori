// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package signon

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
	"github.com/data-insights-ai/aiyori/internal/identity/emergency"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/identity/waysin"
)

// signInFromFlow signs in the account linked to the provider's subject,
// or creates or claims one where the provider's sign-up domains allow it.
func (s *Service) signInFromFlow(ctx context.Context, p SignOnProvider, a arrival) (SignOnOutcome, error) {
	outcome := SignOnOutcome{RedirectTo: a.RedirectTo}
	link, err := s.store.SignOnLinkBySubject(ctx, p.ID, a.Subject)
	if errors.Is(err, identity.ErrNotFound) {
		return s.signUp(ctx, p, a, outcome)
	}
	if err != nil {
		return outcome, fmt.Errorf("look up the link: %w", err)
	}
	err = identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		user, err := tx.UserByID(ctx, link.UserID)
		if err != nil {
			return fmt.Errorf("look up account: %w", err)
		}
		if user.Disabled {
			return identity.ErrSignOnRefused
		}
		// The session first: it locks the account, which an unlinking
		// locks before the link.
		signedIn, err := s.startSignOnSession(ctx, tx, user, link.ID, a)
		if err != nil {
			return err
		}
		outcome.SignedIn = &signedIn
		if err := tx.TouchSignOnLink(ctx, link.ID, s.now()); err != nil {
			return fmt.Errorf("record the link's use: %w", err)
		}
		return nil
	})
	return outcome, err
}

// acceptFromFlow accepts an invitation with the provider's account: a new
// account, or a link to the existing one under the recovery rules.
func (s *Service) acceptFromFlow(ctx context.Context, p SignOnProvider, intent signOnIntent, a arrival) (SignOnOutcome, error) {
	outcome := SignOnOutcome{RedirectTo: a.RedirectTo}
	var isNew bool
	err := identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		invite, err := tx.InviteByID(ctx, intent.InviteID)
		if errors.Is(err, identity.ErrNotFound) || err == nil && !invite.UsableAt(s.now()) {
			return identity.ErrInviteInvalid
		}
		if err != nil {
			return fmt.Errorf("look up invitation: %w", err)
		}
		if err := inviteVouched(ctx, tx, invite, p, a.SignOnAnswer); err != nil {
			return err
		}
		user, created, err := s.inviteeOf(ctx, tx, invite, intent.Name, a.Name)
		if err != nil {
			return err
		}
		isNew = created
		if err := invitations.Accept(ctx, s.kernel, tx, invite.ID, user.ID); err != nil {
			return err
		}
		signedIn, err := s.linkAndSignIn(ctx, tx, user, a)
		outcome.SignedIn = &signedIn
		return err
	})
	if err == nil {
		s.kernel.Record(ctx, identity.Principal{UserID: outcome.SignedIn.User.ID}, audit.InviteAccepted, "invites/"+intent.InviteID.String(),
			map[string]string{"sessionId": outcome.SignedIn.SessionID.String(), "newAccount": strconv.FormatBool(isNew), "method": "sso"})
	}
	return outcome, err
}

// inviteeOf is the account an invitation signs in, checked in tx as a
// passkey registration checks it: the existing account of its address
// (recovery), or a new one it creates.
func (s *Service) inviteeOf(ctx context.Context, tx Store, invite identity.Invite, name, claimed string) (identity.User, bool, error) {
	user, err := tx.UserByEmail(ctx, invite.Email)
	if err == nil {
		// Locked as a claim locks it (claimable), so a claim and this link
		// do not miss each other.
		if err := tx.LockUser(ctx, user.ID); err != nil {
			return identity.User{}, false, fmt.Errorf("lock the account: %w", err)
		}
		// Read again under the lock, as a role or disabling may have changed.
		if user, err = tx.UserByID(ctx, user.ID); err != nil {
			return identity.User{}, false, fmt.Errorf("look up account: %w", err)
		}
		if user.Disabled || invite.Role != user.Role || invite.CreatedAt.Before(user.CreatedAt) {
			return identity.User{}, false, identity.ErrInviteInvalid
		}
		return user, false, invitations.IssuerAllows(ctx, tx, invite, true)
	}
	if !errors.Is(err, identity.ErrNotFound) {
		return identity.User{}, false, fmt.Errorf("look up account: %w", err)
	}
	if err := invitations.IssuerAllows(ctx, tx, invite, invite.NeedsAdmin()); err != nil {
		return identity.User{}, false, err
	}
	if name == "" {
		name = claimed
	}
	user, err = accounts.NewPerson(s.kernel, invite.Email, name, invite.Role)
	if err != nil {
		return identity.User{}, false, err
	}
	if err := accounts.Insert(ctx, tx, user); err != nil {
		return identity.User{}, false, err
	}
	return user, true, nil
}

// newPerson is a new person's account: the name the provider gives, or
// the address's local part, and a WebAuthn handle for later passkeys.
// linkAndSignIn links the provider's subject to user and starts a session.
func (s *Service) linkAndSignIn(ctx context.Context, tx Store, user identity.User, a arrival) (identity.SignedIn, error) {
	link, err := s.insertLink(ctx, tx, user.ID, a.SignOnAnswer)
	if err != nil {
		return identity.SignedIn{}, err
	}
	return s.startSignOnSession(ctx, tx, user, link, a)
}

// insertLink links userID to the answer's subject and returns the link.
func (s *Service) insertLink(ctx context.Context, tx Store, userID uuid.UUID, a SignOnAnswer) (uuid.UUID, error) {
	now := s.now()
	link := identity.SignOnLink{ID: uuid.New(), UserID: userID, ProviderID: a.ProviderID, Issuer: a.Issuer, Subject: a.Subject, CreatedAt: now, LastUsedAt: &now}
	return link.ID, tx.InsertSignOnLink(ctx, link)
}

// linkFromFlow links the person who started it, while their account is
// enabled and the session they started it from is live and still a fresh
// sign-in, and writes them a notice of the link.
func (s *Service) linkFromFlow(ctx context.Context, intent signOnIntent, a SignOnAnswer) (SignOnOutcome, error) {
	outcome := SignOnOutcome{RedirectTo: LinkReturn}
	notice := identity.Notice{UserID: intent.User, Kind: identity.NoticeSignOnLinked, Name: s.providerName(ctx, a.ProviderID)}
	err := identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		user, err := tx.UserByID(ctx, intent.User)
		if err != nil || user.Disabled {
			return identity.ErrSignOnRefused
		}
		sessions, err := s.kernel.LiveSessions(ctx, tx, user.ID)
		if err != nil {
			return fmt.Errorf("list sessions: %w", err)
		}
		i := slices.IndexFunc(sessions, func(x identity.Session) bool { return x.ID == intent.Session })
		if i < 0 {
			return identity.ErrSignOnRefused
		}
		// A session a provider resumed without authenticating again has
		// no time of sign-in, so it is never a recent one.
		if sessions[i].AuthenticatedAt == nil {
			return identity.ErrSignInAgain
		}
		started := identity.Principal{UserID: user.ID, SessionID: intent.Session, SignedInAt: *sessions[i].AuthenticatedAt}
		if err := s.kernel.Fresh(started); err != nil {
			return err
		}
		if _, err := s.insertLink(ctx, tx, user.ID, a); err != nil {
			return err
		}
		return s.kernel.Notify(ctx, tx, notice)
	})
	if err != nil {
		return outcome, err
	}
	outcome.Linked = true
	by := identity.Principal{UserID: intent.User, SessionID: intent.Session}
	s.kernel.Record(ctx, by, audit.SignOnLinked, identity.UserTarget(intent.User), map[string]string{"provider": a.ProviderID.String(), "issuer": a.Issuer})
	s.kernel.Unsent(ctx, by, notice)
	return outcome, nil
}

// providerName names a provider in a notice, its id when it is gone.
func (s *Service) providerName(ctx context.Context, id uuid.UUID) string {
	p, err := s.store.SignOnProvider(ctx, id)
	if err != nil {
		return id.String()
	}
	return p.Name
}

// SignOnLinks lists the caller's links.
func (s *Service) SignOnLinks(ctx context.Context) ([]identity.SignOnLink, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	links, err := s.store.SignOnLinksOfUser(ctx, p.UserID)
	if err != nil {
		return nil, fmt.Errorf("list links: %w", err)
	}
	providers, err := s.store.SignOnProviders(ctx)
	if err != nil {
		return nil, fmt.Errorf("list providers: %w", err)
	}
	for i, l := range links {
		if at := slices.IndexFunc(providers, func(p SignOnProvider) bool { return p.ID == l.ProviderID }); at >= 0 {
			links[i].ProviderName = providers[at].Name
		}
	}
	return links, nil
}

// Unlink removes one of the caller's links and ends the sessions it
// started, in one transaction: removing a way in removes the access it
// gave. Taking access away works with a key too. The last way in stays: without a passkey or another link the
// account could not sign in again. Under SSO only a member's passkeys
// sign nobody in, so for a member only links count. It counts through
// waysin.Of, which locks the account as removing a passkey does, so
// the two at once cannot both remove the last way in.
func (s *Service) Unlink(ctx context.Context, id uuid.UUID) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	var ended []identity.Session
	err = identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if err := keepsAWayIn(ctx, tx, p, id); err != nil {
			return err
		}
		if ended, err = tx.EndLinkSessions(ctx, id, s.now()); err != nil {
			return fmt.Errorf("end the link's sessions: %w", err)
		}
		if len(ended) > 0 {
			if err := identity.EmitSessionsEnded(ctx, tx, p.UserID); err != nil {
				return err
			}
		}
		return tx.DeleteSignOnLink(ctx, id, p.UserID)
	})
	if err != nil {
		return err
	}
	s.kernel.Record(ctx, p, audit.SignOnUnlinked, identity.UserTarget(p.UserID), map[string]string{"link": id.String(), "sessions": identity.SessionIDs(ended)})
	if len(ended) > 0 {
		s.kernel.SessionsEnded(ctx, p.UserID)
	}
	return nil
}

// keepsAWayIn refuses to unlink id unless it is one of p's links and p
// keeps a way in without it. A link whose provider was removed signs
// nobody in: it may go, and it keeps nobody in (waysin.Of counts only
// the others). It holds the sign-on rules first: turning
// "SSO only" on, which deletes the passkeys counted here, waits.
func keepsAWayIn(ctx context.Context, tx Store, p identity.Principal, id uuid.UUID) error {
	if _, err := tx.ShareSignOnRules(ctx); err != nil {
		return fmt.Errorf("read the sign-on rules: %w", err)
	}
	all, usable, err := waysin.Of(ctx, tx, p.UserID)
	if err != nil {
		return err
	}
	mine, err := tx.SignOnLinksOfUser(ctx, p.UserID)
	if err != nil {
		return fmt.Errorf("list links: %w", err)
	}
	if !slices.ContainsFunc(mine, func(l identity.SignOnLink) bool { return l.ID == id }) {
		return identity.ErrNotFound
	}
	passkeys, err := signInPasskeys(ctx, tx, p, all)
	if err != nil {
		return err
	}
	isID := func(l identity.SignOnLink) bool { return l.ID == id }
	if slices.ContainsFunc(usable, isID) && len(usable) == 1 && passkeys == 0 {
		return fmt.Errorf("%w: the last way to sign in stays", identity.ErrConflict)
	}
	return nil
}

// signInPasskeys counts those of p's passkeys that sign p in: none for
// anyone but a guest or an emergency account under SSO only.
func signInPasskeys(ctx context.Context, tx Store, p identity.Principal, passkeys []identity.Passkey) (int, error) {
	if err := emergency.PasskeysAllowed(ctx, tx, p.UserID, p.Role); err != nil {
		if errors.Is(err, identity.ErrForbidden) {
			return 0, nil
		}
		return 0, err
	}
	return len(passkeys), nil
}

// disableProvisioning disables the service accounts the provider's
// provisioning called with, their keys revoked; the provisioning itself
// goes with the provider (the table cascades).
func (s *Service) disableProvisioning(ctx context.Context, tx Store, id uuid.UUID) ([]uuid.UUID, error) {
	provisioning, err := tx.ProvisioningAccountsOfProvider(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list the provider's provisioning: %w", err)
	}
	for _, account := range provisioning {
		if _, err := accounts.DisableIn(ctx, tx, account, s.now()); err != nil {
			return nil, err
		}
	}
	return provisioning, nil
}
