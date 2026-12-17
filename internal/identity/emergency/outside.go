// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package emergency

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/waysin"
)

// Locked is what a transaction locks for a change that can leave someone's
// passkeys outside the emergency accounts (a list change, a role change),
// in the lock order: the sign-on rules, under "SSO only" every passkey,
// then the admins. The rules stay as read until it ends.
type Locked struct {
	SSOOnly bool
	Admins  []uuid.UUID
}

// Lock locks, in tx, the rules, the passkeys when "SSO only" is on, then
// the admins.
func Lock(ctx context.Context, tx identity.Store) (Locked, error) {
	rules, err := tx.ShareSignOnRules(ctx)
	if err != nil {
		return Locked{}, fmt.Errorf("read the sign-on rules: %w", err)
	}
	if rules.SSOOnly {
		if err := tx.LockPasskeys(ctx); err != nil {
			return Locked{}, fmt.Errorf("lock the passkeys: %w", err)
		}
	}
	admins, err := tx.LockAdmins(ctx)
	if err != nil {
		return Locked{}, fmt.Errorf("lock the admins: %w", err)
	}
	return Locked{SSOOnly: rules.SSOOnly, Admins: admins}, nil
}

// End ends, under "SSO only", what the change left outside the emergency
// accounts (EndOutside).
func (h Locked) End(ctx context.Context, tx identity.Store, now time.Time) (Ended, error) {
	if !h.SSOOnly {
		return Ended{}, nil
	}
	return EndOutside(ctx, tx, now)
}

// TurnOn does in tx what turning "SSO only" on does, in the lock order:
// it holds the rules, so registrations and changes that read them
// (Lock) finish first or wait and read them anew, then every passkey,
// then the admins, refuses without an enabled
// emergency account with a passkey, revokes the pending invitations but
// guests' and the operator's, and ends the sessions and deletes the
// passkeys of everyone but the emergency accounts and guests. The
// invitations go before the passkeys: a registration that accepted its
// invitation first commits first, and its passkey and session end too;
// one that comes later finds the invitation revoked.
func TurnOn(ctx context.Context, tx identity.Store, now time.Time) (Ended, error) {
	if _, err := tx.LockSignOnRules(ctx); err != nil {
		return Ended{}, fmt.Errorf("lock the sign-on rules: %w", err)
	}
	if err := tx.LockPasskeys(ctx); err != nil {
		return Ended{}, fmt.Errorf("lock the passkeys: %w", err)
	}
	if err := waysin.EmergencyAccess(ctx, tx, uuid.Nil()); err != nil {
		return Ended{}, err
	}
	invites, err := tx.RevokeInvitesUnderSSOOnly(ctx, now)
	if err != nil {
		return Ended{}, fmt.Errorf("revoke invitations: %w", err)
	}
	ended, err := EndOutside(ctx, tx, now)
	ended.Invites = invites
	return ended, err
}

// Ended is what a change under "SSO only" ended: the sessions, the
// owners of the deleted passkeys (one per passkey) and the revoked
// invitations.
type Ended struct {
	Sessions []identity.Session
	Owners   []uuid.UUID
	Invites  int
}

// EndOutside ends, in tx with the passkeys locked, the passkey sessions
// and deletes the passkeys of everyone but guests and the emergency
// accounts; their owners hear session.ended and passkey.removed. A
// member it leaves with no link gets back in with an admin's recovery
// invitation, accepted through a provider (invitations.ssoOnlyLimits);
// nothing claims their account by its address.
func EndOutside(ctx context.Context, tx identity.Store, now time.Time) (Ended, error) {
	sessions, err := tx.EndPasskeySessionsOutside(ctx, now)
	if err != nil {
		return Ended{}, fmt.Errorf("end the passkeys' sessions: %w", err)
	}
	owners, err := tx.DeletePasskeysOutside(ctx)
	if err != nil {
		return Ended{}, fmt.Errorf("delete the passkeys: %w", err)
	}
	e := Ended{Sessions: sessions, Owners: owners}
	if err := identity.EmitSessionsEnded(ctx, tx, e.sessionUsers()...); err != nil {
		return Ended{}, err
	}
	for _, id := range distinct(owners) {
		if err := tx.Emit(ctx, identity.PasskeyRemovedEvent(id)); err != nil {
			return Ended{}, err
		}
	}
	return e, nil
}

// Details are the counts for the audit entry.
func (e Ended) Details() map[string]string {
	return map[string]string{
		"sessions": strconv.Itoa(len(e.Sessions)), "passkeys": strconv.Itoa(len(e.Owners)),
		"invitations": strconv.Itoa(e.Invites),
	}
}

// Notify runs, after the commit, the hook of ended sessions per person,
// which disconnects their realtime connections.
func (e Ended) Notify(ctx context.Context, k identity.Kernel) {
	for _, id := range e.sessionUsers() {
		k.SessionsEnded(ctx, id)
	}
}

func (e Ended) sessionUsers() []uuid.UUID {
	ids := make([]uuid.UUID, len(e.Sessions))
	for i, s := range e.Sessions {
		ids[i] = s.UserID
	}
	return distinct(ids)
}

func distinct(ids []uuid.UUID) []uuid.UUID {
	return slices.Compact(slices.SortedFunc(slices.Values(ids), func(a, b uuid.UUID) int { return a.Compare(b) }))
}
