// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package accounts

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/emergency"
	"github.com/data-insights-ai/aiyori/internal/identity/sessions"
)

// LoginStart is what the browser needs to sign in with a passkey.
type LoginStart struct {
	CeremonyID string
	// Options are WebAuthn PublicKeyCredentialRequestOptions as JSON; they
	// name no account, so the browser offers every passkey it has for
	// Aiyori.
	Options []byte
}

// BeginLogin starts a passkey sign-in. With confirm, the person of the
// browser's session confirms who they are for a change that needs a
// recent sign-in (identity.FreshSession): only their passkeys are offered,
// and the ceremony is bound to them, so FinishLogin cannot switch the
// session to another person whose passkey the browser also holds.
func (s *Service) BeginLogin(ctx context.Context, confirm bool) (LoginStart, error) {
	if err := s.kernel.AllowStart(ctx, false); err != nil {
		return LoginStart{}, err
	}
	ceremony := identity.Ceremony{Kind: identity.CeremonyLogin}
	var allowed []identity.Passkey
	if confirm {
		held := sessions.Held(ctx)
		if held.SessionID == (uuid.UUID{}) {
			return LoginStart{}, identity.ErrUnauthenticated
		}
		passkeys, err := s.store.PasskeysOfUser(ctx, held.UserID)
		if err != nil {
			return LoginStart{}, fmt.Errorf("passkeys of the person: %w", err)
		}
		if len(passkeys) == 0 { // an empty list would offer every passkey
			return LoginStart{}, identity.ErrCeremonyFailed
		}
		ceremony.UserID, ceremony.SessionID, allowed = held.UserID, held.SessionID, passkeys
	}
	options, state, err := s.kernel.Passkeys().BeginLogin(allowed)
	if err != nil {
		return LoginStart{}, fmt.Errorf("passkey options: %w", err)
	}
	ceremony.State = state
	id, err := s.kernel.Ceremonies().Save(ctx, ceremony, s.kernel.Settings().CeremonyLifetime)
	if err != nil {
		return LoginStart{}, fmt.Errorf("save ceremony: %w", err)
	}
	return LoginStart{CeremonyID: id, Options: options}, nil
}

// FinishLogin verifies the passkey's answer and starts a session, which
// replaces the browser's. A confirming ceremony (BeginLogin) takes only
// an answer of its person's passkey, and only while the session it
// confirms is the one the new session replaces, checked in the same
// transaction: anything else rolls back, so no session is started or
// ended. The audit log gets the sign-in, or a failure: without an actor
// for a sign-in, as a passkey that does not verify names nobody for sure,
// and with the confirming person for a confirmation.
func (s *Service) FinishLogin(ctx context.Context, ceremonyID string, answer []byte, userAgent string) (identity.SignedIn, error) {
	signedIn, confirmer, err := s.finishLogin(ctx, ceremonyID, answer, userAgent)
	switch {
	case err == nil:
		s.kernel.Record(ctx, identity.Principal{UserID: signedIn.User.ID}, audit.SessionSignedIn, identity.SessionTarget(signedIn.SessionID), nil)
		sessions.EndReplaced(ctx, s.kernel, signedIn)
	case errors.Is(err, identity.ErrCeremonyFailed):
		s.kernel.Audit(ctx, audit.Entry{Action: audit.SessionSignInFailed, Target: "sessions", Actor: confirmer, Outcome: audit.OutcomeFailure})
	case errors.Is(err, identity.ErrForbidden):
		s.kernel.Audit(ctx, audit.Entry{
			Action: audit.SessionSignInFailed, Target: "sessions", Outcome: audit.OutcomeDenied, Details: map[string]string{"reason": "sso-only"},
		})
	}
	return signedIn, err
}

// finishLogin also returns the person a confirming ceremony is for, whom
// its failure names.
func (s *Service) finishLogin(ctx context.Context, ceremonyID string, answer []byte, userAgent string) (identity.SignedIn, uuid.UUID, error) {
	c, err := s.take(ctx, ceremonyID, identity.CeremonyLogin)
	if err != nil {
		return identity.SignedIn{}, uuid.UUID{}, err
	}
	user, credential, known, err := s.verify(ctx, c, answer)
	if err != nil {
		return identity.SignedIn{}, c.UserID, err
	}
	var signedIn identity.SignedIn
	err = s.store.InTx(ctx, func(ctx context.Context, tx identity.Store) error {
		// The passkey's row first: a change of who keeps a passkey under
		// "SSO only" locks it before it decides, so this sign-in either
		// commits first and its session is ended with the passkey, or
		// finds the passkey gone or no longer allowed.
		err := tx.UpdatePasskeyUse(ctx, credential.ID, credential.Data, s.kernel.Now())
		if errors.Is(err, identity.ErrNotFound) {
			return fmt.Errorf("%w: the passkey was removed", identity.ErrCeremonyFailed)
		}
		if err != nil {
			return fmt.Errorf("record passkey use: %w", err)
		}
		if err := emergency.PasskeysAllowed(ctx, tx, user.ID, user.Role); err != nil {
			return err
		}
		session := identity.Session{UserAgent: userAgent, Passkey: used(known, credential)}
		signedIn, err = s.startSession(ctx, tx, user, session, identity.ErrCeremonyFailed) // as owner answers
		if err == nil && c.SessionID != (uuid.UUID{}) && signedIn.Replaced.SessionID != c.SessionID {
			// The confirmed session ended meanwhile (signed out, revoked):
			// a confirmation never becomes a sign-in of its own.
			return fmt.Errorf("%w: the confirmed session has ended", identity.ErrCeremonyFailed)
		}
		return err
	})
	if err != nil {
		return identity.SignedIn{}, c.UserID, err
	}
	return signedIn, c.UserID, nil
}

// startSession starts the session of a passkey in tx, replacing the
// browser's; an account that ended since it was read is refused.
func (s *Service) startSession(ctx context.Context, tx identity.Store, user identity.User, session identity.Session, refused error) (identity.SignedIn, error) {
	signedIn, err := sessions.Start(ctx, s.kernel, tx, user, session, sessions.Held(ctx))
	if errors.Is(err, sessions.ErrAccountEnded) {
		return identity.SignedIn{}, fmt.Errorf("%w: %w", refused, err)
	}
	return signedIn, err
}

// verify checks a passkey's answer to the ceremony c: the person it
// names, the credential and that person's passkeys. A confirming ceremony
// takes only its person's passkey, from the session it confirms.
func (s *Service) verify(ctx context.Context, c identity.Ceremony, answer []byte) (identity.User, identity.Credential, []identity.Passkey, error) {
	confirming := c.UserID != (uuid.UUID{})
	if held := sessions.Held(ctx); confirming && (held.UserID != c.UserID || held.SessionID != c.SessionID) {
		return identity.User{}, identity.Credential{}, nil, fmt.Errorf("%w: the confirming session has ended", identity.ErrCeremonyFailed)
	}
	var lookupErr error // a failing store, as opposed to an unknown or disabled owner
	var known []identity.Passkey
	user, credential, err := s.kernel.Passkeys().FinishLogin(c.State, answer, func(handle []byte) (identity.User, []identity.Passkey, error) {
		u, passkeys, err := s.owner(ctx, handle)
		if err == nil && confirming && u.ID != c.UserID {
			return identity.User{}, nil, identity.ErrNotFound // another person's passkey
		}
		known = passkeys
		if err != nil && !errors.Is(err, identity.ErrNotFound) && !errors.Is(err, identity.ErrForbidden) {
			lookupErr = err
		}
		return u, passkeys, err
	})
	if lookupErr != nil {
		return identity.User{}, identity.Credential{}, nil, fmt.Errorf("look up passkey owner: %w", lookupErr)
	}
	if err != nil {
		return identity.User{}, identity.Credential{}, nil, fmt.Errorf("%w: %w", identity.ErrCeremonyFailed, err)
	}
	if confirming && user.ID != c.UserID {
		return identity.User{}, identity.Credential{}, nil, fmt.Errorf("%w: another person's passkey", identity.ErrCeremonyFailed)
	}
	return user, credential, known, nil
}

// owner is the person a passkey answer names, with their passkeys. A
// disabled account has no passkeys that verify.
func (s *Service) owner(ctx context.Context, handle []byte) (identity.User, []identity.Passkey, error) {
	user, err := s.store.UserByHandle(ctx, handle)
	if err != nil {
		return identity.User{}, nil, err
	}
	if user.Disabled {
		return identity.User{}, nil, identity.ErrForbidden
	}
	passkeys, err := s.store.PasskeysOfUser(ctx, user.ID)
	return user, passkeys, err
}

// used is the id of the passkey among known whose credential signed in,
// which the session remembers so removing the passkey ends it.
func used(known []identity.Passkey, credential identity.Credential) *uuid.UUID {
	for _, p := range known {
		if bytes.Equal(p.Credential.ID, credential.ID) {
			return &p.ID
		}
	}
	return nil
}
