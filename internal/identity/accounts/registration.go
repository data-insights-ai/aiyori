// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package accounts

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/emergency"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/identity/sessions"
)

// RegistrationStart is what the browser needs to create a passkey.
type RegistrationStart struct {
	CeremonyID string
	// Options are WebAuthn PublicKeyCredentialCreationOptions as JSON.
	Options []byte
	Email   string
	// Existing is true when the invitation adds a passkey to an account
	// that exists already; the display name is then ignored.
	Existing bool
}

// BeginRegistration starts creating a passkey for the invitation of token.
func (s *Service) BeginRegistration(ctx context.Context, token, displayName, passkeyName string) (RegistrationStart, error) {
	// Checked before the browser creates a passkey: a failure after that
	// would leave a passkey on the device that the server never stored.
	keyName, err := identity.NormalizeName("passkey name", passkeyName)
	if err != nil {
		return RegistrationStart{}, err
	}
	invite, err := invitations.Usable(ctx, s.kernel, token)
	if err != nil {
		return RegistrationStart{}, err
	}
	user, existing, isNew, err := s.registrant(ctx, invite, displayName)
	if err != nil {
		return RegistrationStart{}, err
	}
	// Under "SSO only" only an emergency account or a guest registers a
	// passkey, the operator's invitation (aiyori invite) too: it is how an
	// emergency account gets in again. Checked again at the end, in the
	// transaction.
	if err := emergency.PasskeysAllowed(ctx, s.store, user.ID, user.Role); err != nil {
		return RegistrationStart{}, err
	}
	if err := s.kernel.AllowStart(ctx, true); err != nil {
		return RegistrationStart{}, err
	}
	options, state, err := s.kernel.Passkeys().BeginRegistration(user, existing)
	if err != nil {
		return RegistrationStart{}, fmt.Errorf("passkey options: %w", err)
	}
	id, err := s.kernel.Ceremonies().Save(ctx, identity.Ceremony{
		Kind: identity.CeremonyRegistration, State: state, InviteID: invite.ID,
		UserID: user.ID, New: isNew, Email: user.Email, Role: user.Role,
		DisplayName: user.DisplayName, Handle: user.Handle, PasskeyName: keyName,
	}, s.kernel.Settings().CeremonyLifetime)
	if err != nil {
		return RegistrationStart{}, fmt.Errorf("save ceremony: %w", err)
	}
	return RegistrationStart{CeremonyID: id, Options: options, Email: invite.Email, Existing: !isNew}, nil
}

// registrant is the account an invitation registers a passkey for: the
// existing account of its address, or a new one.
func (s *Service) registrant(ctx context.Context, invite identity.Invite, displayName string) (identity.User, []identity.Passkey, bool, error) {
	user, err := s.store.UserByEmail(ctx, invite.Email)
	if err == nil {
		if err := s.recovers(ctx, invite, user); err != nil {
			return identity.User{}, nil, false, err
		}
		existing, err := s.store.PasskeysOfUser(ctx, user.ID)
		return user, existing, false, err
	}
	if !errors.Is(err, identity.ErrNotFound) {
		return identity.User{}, nil, false, fmt.Errorf("look up account: %w", err)
	}
	if err := invitations.IssuerAllows(ctx, s.store, invite, invite.NeedsAdmin()); err != nil {
		return identity.User{}, nil, false, err
	}
	name, err := identity.NormalizeName("display name", displayName)
	if err != nil {
		return identity.User{}, nil, false, err
	}
	handle := make([]byte, 32)
	if _, err := io.ReadFull(s.kernel.Random(), handle); err != nil {
		return identity.User{}, nil, false, fmt.Errorf("random user handle: %w", err)
	}
	return identity.User{ID: uuid.New(), Kind: identity.KindPerson, Email: invite.Email, DisplayName: name, Role: invite.Role, Handle: handle}, nil, true, nil
}

// FinishRegistration verifies the new passkey, creates the account when it
// is new, uses up the invitation, writes the person a notice of the new
// passkey and signs them in, all at once.
func (s *Service) FinishRegistration(ctx context.Context, ceremonyID string, answer []byte, userAgent string) (identity.SignedIn, error) {
	c, err := s.take(ctx, ceremonyID, identity.CeremonyRegistration)
	if err != nil {
		return identity.SignedIn{}, err
	}
	user := identity.User{
		ID: c.UserID, Kind: identity.KindPerson, Email: c.Email, DisplayName: c.DisplayName, Role: c.Role, Handle: c.Handle, CreatedAt: s.kernel.Now(),
	}
	var existing []identity.Passkey
	if !c.New {
		if user, existing, err = s.recoveredAccount(ctx, c); err != nil {
			return identity.SignedIn{}, err
		}
	}
	credential, err := s.kernel.Passkeys().FinishRegistration(user, existing, c.State, answer)
	if err != nil {
		return identity.SignedIn{}, fmt.Errorf("%w: %w", identity.ErrCeremonyFailed, err)
	}
	var signedIn identity.SignedIn
	notice := identity.Notice{UserID: user.ID, Kind: identity.NoticePasskeyAdded, Name: c.PasskeyName}
	err = s.store.InTx(ctx, func(ctx context.Context, tx identity.Store) error {
		// The rules first, the lock order's first step: turning "SSO only"
		// on waits until this commits, and then deletes this passkey with
		// the others, or this waits for it and is refused below.
		if _, err := tx.ShareSignOnRules(ctx); err != nil {
			return fmt.Errorf("read the sign-on rules: %w", err)
		}
		// An existing account is locked as a sign-on claiming it locks it
		// (signon.claimable), so the claim sees this passkey or this
		// registration waits for the claim's link.
		if !c.New {
			if err := tx.LockUser(ctx, user.ID); err != nil {
				return fmt.Errorf("lock the account: %w", err)
			}
		}
		// "SSO only" may have been turned on, or the account taken off the
		// emergency accounts, since the registration began.
		if err := emergency.PasskeysAllowed(ctx, tx, user.ID, user.Role); err != nil {
			return err
		}
		if err := s.accept(ctx, tx, c, user); err != nil {
			return err
		}
		passkey, err := s.addPasskey(ctx, tx, notice, credential)
		if err != nil {
			return err
		}
		signedIn, err = s.startSession(ctx, tx, user, identity.Session{UserAgent: userAgent, Passkey: &passkey.ID}, identity.ErrInviteInvalid) // as recovers answers
		return err
	})
	if err != nil {
		return identity.SignedIn{}, err
	}
	sessions.EndReplaced(ctx, s.kernel, signedIn)
	s.kernel.Record(ctx, identity.Principal{UserID: user.ID}, audit.InviteAccepted, "invites/"+c.InviteID.String(),
		map[string]string{"sessionId": signedIn.SessionID.String(), "newAccount": strconv.FormatBool(c.New)})
	s.kernel.Unsent(ctx, identity.Principal{UserID: user.ID}, notice)
	return signedIn, nil
}

// addPasskey stores the passkey of notice's person with the notice of it.
func (s *Service) addPasskey(ctx context.Context, tx identity.Store, notice identity.Notice, credential identity.Credential) (identity.Passkey, error) {
	passkey := identity.Passkey{ID: uuid.New(), UserID: notice.UserID, Credential: credential, Name: notice.Name, CreatedAt: s.kernel.Now()}
	if err := tx.InsertPasskey(ctx, passkey); err != nil {
		return identity.Passkey{}, fmt.Errorf("store passkey: %w", err)
	}
	return passkey, s.kernel.Notify(ctx, tx, notice)
}

// recoveredAccount checks again, after the ceremony, that the invitation
// may still add a passkey to the account, and returns it with its passkeys.
func (s *Service) recoveredAccount(ctx context.Context, c identity.Ceremony) (identity.User, []identity.Passkey, error) {
	user, err := s.store.UserByID(ctx, c.UserID)
	if err != nil {
		return identity.User{}, nil, fmt.Errorf("look up account: %w", err)
	}
	invite, err := s.store.InviteByID(ctx, c.InviteID)
	if err != nil {
		return identity.User{}, nil, fmt.Errorf("look up invitation: %w", err)
	}
	if !invite.UsableAt(s.kernel.Now()) {
		return identity.User{}, nil, identity.ErrInviteInvalid
	}
	if err := s.recovers(ctx, invite, user); err != nil {
		return identity.User{}, nil, err
	}
	existing, err := s.store.PasskeysOfUser(ctx, user.ID)
	if err != nil {
		return identity.User{}, nil, fmt.Errorf("look up passkeys: %w", err)
	}
	return user, existing, nil
}

// recovers accepts an invitation for an existing account (recovery) only
// when it was issued for that account as it is: enabled, at the
// invitation's address (a provider may have changed it since), with the
// invitation's role, and after the account existed. Its issuer must be an
// admin still, as only admins may invite an existing account.
func (s *Service) recovers(ctx context.Context, invite identity.Invite, user identity.User) error {
	if user.Disabled || user.Email != invite.Email || invite.Role != user.Role || invite.CreatedAt.Before(user.CreatedAt) {
		return identity.ErrInviteInvalid
	}
	return invitations.IssuerAllows(ctx, s.store, invite, true)
}

// accept marks the invitation used. For a new account it first checks
// again, inside the transaction, that the invitation and its issuer still
// allow it, and stores the account. The address has no other pending
// invitation: the store keeps one.
func (s *Service) accept(ctx context.Context, tx identity.Store, c identity.Ceremony, user identity.User) error {
	if c.New {
		if err := s.createAccount(ctx, tx, user, c.InviteID); err != nil {
			return err
		}
	}
	return invitations.Accept(ctx, s.kernel, tx, c.InviteID, user.ID)
}

func (s *Service) createAccount(ctx context.Context, tx identity.Store, user identity.User, inviteID uuid.UUID) error {
	if err := invitations.StillUsable(ctx, s.kernel, tx, inviteID); err != nil {
		return err
	}
	// Created otherwise during the ceremony: this invitation was for a new
	// account and recovers none.
	switch _, err := tx.UserByEmail(ctx, user.Email); {
	case err == nil:
		return identity.ErrInviteInvalid
	case !errors.Is(err, identity.ErrNotFound):
		return fmt.Errorf("look up account: %w", err)
	}
	return Insert(ctx, tx, user)
}
