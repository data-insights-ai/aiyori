// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package sessions

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// maxUserAgent bounds the stored User-Agent, which the client chooses.
const maxUserAgent = 300

// ErrAccountEnded refuses a session of an account that was disabled or
// deleted since the sign-in read it.
var ErrAccountEnded = errors.New("sessions: the account is disabled or deleted")

// Start stores session for user in tx: a new token, its lifetime and the
// session's origin (its user agent, a sign-on's provider, link and sid).
// The new cookie replaces the one the browser held, so replaced, the
// browser's session when the sign-in began (Held), ends in the same
// transaction; signing in again never leaves a session behind that no
// browser holds. It locks the account first and reads it again
// (ErrAccountEnded): a disabling that runs at the same time either finds
// this session and ends it, or is seen here, so no session outlives it to
// work again once the account is enabled. The caller calls EndReplaced once tx committed. It opens
// no transaction; registration, sign-in and sign-on start a session in
// theirs.
func Start(
	ctx context.Context, k identity.Kernel, tx identity.Store, user identity.User, session identity.Session, replaced identity.Principal,
) (identity.SignedIn, error) {
	user, err := enabled(ctx, tx, user.ID)
	if err != nil {
		return identity.SignedIn{}, err
	}
	token, hash, err := identity.NewToken(k.Random())
	if err != nil {
		return identity.SignedIn{}, err
	}
	now := k.Now()
	ended, err := endHeld(ctx, tx, replaced, now)
	if err != nil {
		return identity.SignedIn{}, err
	}
	session.ID, session.TokenHash, session.UserID = uuid.New(), hash, user.ID
	session.UserAgent = identity.Truncate(session.UserAgent, maxUserAgent)
	session.CreatedAt, session.LastSeenAt, session.ExpiresAt = now, now, now.Add(k.Settings().SessionLifetime)
	if session.SignOnProvider == nil { // a passkey proved the person just now
		session.AuthenticatedAt = &now
	}
	if err := tx.InsertSession(ctx, session); err != nil {
		return identity.SignedIn{}, fmt.Errorf("store session: %w", err)
	}
	// The person is in: no sign-on claims the account by its address from
	// now on (signon claimable), even when it loses its ways in later.
	if err := tx.SetClaimable(ctx, user.ID, false); err != nil {
		return identity.SignedIn{}, fmt.Errorf("clear the claim mark: %w", err)
	}
	return identity.SignedIn{User: user, SessionID: session.ID, Token: token, ExpiresAt: session.ExpiresAt, Replaced: ended}, nil
}

// enabled locks the account until tx ends and returns it as it is now.
func enabled(ctx context.Context, tx identity.Store, id uuid.UUID) (identity.User, error) {
	err := tx.LockUser(ctx, id)
	if err == nil {
		var user identity.User
		if user, err = tx.UserByID(ctx, id); err == nil && !user.Disabled {
			return user, nil
		}
	}
	if err != nil && !errors.Is(err, identity.ErrNotFound) {
		return identity.User{}, fmt.Errorf("lock the account: %w", err)
	}
	return identity.User{}, ErrAccountEnded
}

// endHeld revokes the held session and writes its session.ended; it
// returns whose session it ended, nobody's when none was held or the
// session had ended meanwhile.
func endHeld(ctx context.Context, tx identity.Store, held identity.Principal, now time.Time) (identity.Principal, error) {
	if held.SessionID == (uuid.UUID{}) {
		return identity.Principal{}, nil
	}
	err := tx.RevokeSession(ctx, held.SessionID, held.UserID, now)
	if errors.Is(err, identity.ErrNotFound) {
		return identity.Principal{}, nil
	}
	if err != nil {
		return identity.Principal{}, fmt.Errorf("end the replaced session: %w", err)
	}
	if err := identity.EmitSessionsEnded(ctx, tx, held.UserID); err != nil {
		return identity.Principal{}, err
	}
	return held, nil
}

// EndReplaced does, after the commit, what ending signedIn's replaced
// session needs outside the transaction: the audit entry and refusing the
// session's realtime connections. Every caller of Start calls it.
func EndReplaced(ctx context.Context, k identity.Kernel, signedIn identity.SignedIn) {
	replaced := signedIn.Replaced
	if replaced.SessionID == (uuid.UUID{}) {
		return
	}
	k.Record(ctx, identity.Principal{UserID: signedIn.User.ID, SessionID: signedIn.SessionID}, audit.SessionRevoked,
		identity.SessionTarget(replaced.SessionID), map[string]string{"reason": "signed_in_again", "replacedBy": signedIn.SessionID.String()})
	k.SessionsEnded(ctx, replaced.UserID)
}

// Held is the browser session a request came with, or nobody's: the
// session a sign-in from that browser replaces (Start).
func Held(ctx context.Context) identity.Principal {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil || p.ViaKey() {
		return identity.Principal{}
	}
	return identity.Principal{UserID: p.UserID, SessionID: p.SessionID}
}
