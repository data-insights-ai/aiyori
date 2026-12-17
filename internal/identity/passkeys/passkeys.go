// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package passkeys

import (
	"context"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/waysin"
)

// Mine lists the caller's passkeys, oldest first.
func (s *Service) Mine(ctx context.Context) ([]identity.Passkey, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	return s.store.PasskeysOfUser(ctx, p.UserID)
}

// Of lists a person's passkeys, for an admin.
func (s *Service) Of(ctx context.Context, userID uuid.UUID) ([]identity.Passkey, error) {
	if _, err := s.kernel.RequireAdmin(ctx); err != nil {
		return nil, err
	}
	if _, err := s.store.UserByID(ctx, userID); err != nil {
		return nil, err
	}
	return s.store.PasskeysOfUser(ctx, userID)
}

// RemoveMine removes one of the caller's passkeys and ends the sessions
// it started. It lowers access, so an API key may.
func (s *Service) RemoveMine(ctx context.Context, id uuid.UUID) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	return s.remove(ctx, p, p.UserID, id)
}

// Remove removes a person's passkey for an admin, as RemoveMine does.
// Other admins' passkeys need a browser session, as disabling an admin
// does: an admin API key reaches members and its own admin, as
// RemoveMine lets it.
func (s *Service) Remove(ctx context.Context, userID, id uuid.UUID) error {
	p, err := s.kernel.RequireAdmin(ctx)
	if err != nil {
		return err
	}
	target, err := s.store.UserByID(ctx, userID)
	if err != nil {
		return err
	}
	if target.Role == identity.RoleAdmin && target.ID != p.UserID && p.ViaKey() {
		return identity.ErrForbidden
	}
	return s.remove(ctx, p, userID, id)
}

// remove deletes the passkey and ends its sessions in one transaction
// (removeIn), then records it.
func (s *Service) remove(ctx context.Context, p identity.Principal, userID, id uuid.UUID) error {
	var ended []identity.Session
	err := identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		var err error
		ended, err = s.removeIn(ctx, tx, userID, id)
		return err
	})
	if err != nil {
		return err
	}
	s.kernel.Record(ctx, p, audit.PasskeyRemoved, identity.UserTarget(userID), map[string]string{"passkey": id.String(), "sessions": identity.SessionIDs(ended)})
	if len(ended) > 0 {
		s.kernel.SessionsEnded(ctx, userID)
	}
	return nil
}

// removeIn removes the passkey in tx. The last way in stays: the last
// passkey of an account without a sign-on link that signs in would leave
// it unable to sign in again; waysin.Of locks the account, as Unlink
// does, so it waits for any such removal still running. Under "SSO
// only" an emergency account's passkey also keeps an enabled emergency
// account with one (waysin.KeepsEmergencyAccess). It locks
// first and decides then. The passkey first, as a sign-in with it does
// (it updates the row, then starts a session that needs the account): a
// sign-in still running commits first and its session ends too, and an
// unknown id is refused before anything else is held. Then the admins,
// as turning "SSO only" on locks them before it checks for emergency
// access, so the two wait for each other and each sees the other's
// outcome; then the account (waysin.Of).
func (s *Service) removeIn(ctx context.Context, tx Store, userID, id uuid.UUID) ([]identity.Session, error) {
	if err := tx.LockPasskey(ctx, id, userID); err != nil {
		return nil, err
	}
	if _, err := tx.LockAdmins(ctx); err != nil {
		return nil, fmt.Errorf("lock the admins: %w", err)
	}
	passkeys, links, err := waysin.Of(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	if len(passkeys) == 1 && len(links) == 0 {
		return nil, fmt.Errorf("%w: the last way to sign in stays", identity.ErrConflict)
	}
	ended, err := tx.EndPasskeySessions(ctx, id, s.kernel.Now())
	if err != nil {
		return nil, fmt.Errorf("end the passkey's sessions: %w", err)
	}
	if len(ended) > 0 {
		if err := identity.EmitSessionsEnded(ctx, tx, userID); err != nil {
			return nil, err
		}
	}
	if err := tx.DeletePasskey(ctx, id, userID); err != nil {
		return nil, err
	}
	if err := waysin.KeepsEmergencyAccess(ctx, tx, uuid.Nil()); err != nil {
		return nil, err
	}
	return ended, tx.Emit(ctx, identity.PasskeyRemovedEvent(userID))
}
