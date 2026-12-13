// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invitations

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/bds421/rho-kit/security/v2/apikey"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Accepting an invitation runs in the transaction of the registration or
// sign-on that uses it (internal/identity/accounts, signon); these steps
// open none.

// Usable returns the invitation of token, or identity.ErrInviteInvalid.
func Usable(ctx context.Context, k identity.Kernel, token string) (identity.Invite, error) {
	sum := apikey.Hash(token)
	invite, err := k.Store().InviteByTokenHash(ctx, sum[:])
	if errors.Is(err, identity.ErrNotFound) {
		return identity.Invite{}, identity.ErrInviteInvalid
	}
	if err != nil {
		return identity.Invite{}, fmt.Errorf("look up invitation: %w", err)
	}
	if !invite.UsableAt(k.Now()) {
		return identity.Invite{}, identity.ErrInviteInvalid
	}
	return invite, nil
}

// IssuerAllows checks, when an invitation is used, that its issuer could
// issue it still: an enabled account, and an admin if issuing it needed
// one or the workspace now lets only admins invite (read through store,
// in the caller's transaction). The operator command's invitations have
// no issuer.
func IssuerAllows(ctx context.Context, store identity.Store, invite identity.Invite, needsAdmin bool) error {
	if invite.CreatedBy == nil {
		return nil
	}
	if !needsAdmin {
		w, err := store.Workspace(ctx)
		if err != nil {
			return fmt.Errorf("read the workspace: %w", err)
		}
		needsAdmin = w.Invitations == identity.WhoAdmins
	}
	issuer, err := store.UserByID(ctx, *invite.CreatedBy)
	switch {
	case errors.Is(err, identity.ErrNotFound):
		return identity.ErrInviteInvalid
	case err != nil:
		return fmt.Errorf("look up the invitation's issuer: %w", err)
	case issuer.Disabled, needsAdmin && issuer.Role != identity.RoleAdmin:
		return identity.ErrInviteInvalid
	}
	return nil
}

// StillUsable reads the invitation inviteID again in tx and checks that
// it and its issuer still allow a new account: the check registration
// repeats inside its transaction.
func StillUsable(ctx context.Context, k identity.Kernel, tx identity.Store, inviteID uuid.UUID) error {
	invite, err := tx.InviteByID(ctx, inviteID)
	if err != nil {
		return fmt.Errorf("look up invitation: %w", err)
	}
	if !invite.UsableAt(k.Now()) {
		return identity.ErrInviteInvalid
	}
	return IssuerAllows(ctx, tx, invite, invite.NeedsAdmin())
}

// Accept marks the invitation inviteID used by userID in tx. One whose
// link went by mail confirms the account's address. A guest's stores its
// access until the invitation's end and announces it (guest.admitted), so
// chat adds it to the invitation's channels. The operator's, which only
// recovers an existing guest (Bootstrap), leaves its access and channels
// as they are.
func Accept(ctx context.Context, k identity.Kernel, tx identity.Store, inviteID, userID uuid.UUID) error {
	if err := tx.AcceptInvite(ctx, inviteID, userID, k.Now()); err != nil {
		return err
	}
	invite, err := tx.InviteByID(ctx, inviteID)
	if err != nil {
		return fmt.Errorf("look up invitation: %w", err)
	}
	if invite.Mailed {
		if err := tx.ConfirmEmail(ctx, userID, invite.Email, k.Now()); err != nil {
			return fmt.Errorf("confirm the address: %w", err)
		}
	}
	if invite.Role != identity.RoleGuest || invite.GuestUntil == nil {
		return nil
	}
	if invite.CreatedBy == nil {
		// An empty CreatedBy is always the operator's (Bootstrap), which
		// for a guest only recovers an existing one: its stored access
		// stays as it is.
		access, err := tx.GuestsOf(ctx, []uuid.UUID{userID})
		if err != nil {
			return fmt.Errorf("read the guest's access: %w", err)
		}
		if len(access) > 0 {
			return nil
		}
	}
	if err := tx.AdmitGuest(ctx, identity.Guest{UserID: userID, ExpiresAt: *invite.GuestUntil, InvitedBy: invite.CreatedBy, CreatedAt: k.Now()}); err != nil {
		return fmt.Errorf("admit the guest: %w", err)
	}
	return tx.Emit(ctx, identity.GuestAdmittedEvent(userID))
}
