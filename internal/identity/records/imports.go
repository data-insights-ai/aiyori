// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
)

// ImportPerson returns the account of an imported person (internal/modules/imports):
// the account of the address, whatever its kind of sign-in, or a new
// member's account without passkey, sign-on link or invitation, which
// sends no mail. The person signs in once an admin invites the address,
// which adds a passkey to the account (recovery), or with a sign-on that
// may sign up the address (signon claims the account once). A person who left the
// source system gets a disabled account. A new account gets id, which the
// importer derives from the person's key, so an import that stopped
// before it recorded the account finds it again. True when the account
// is the import's (it has id), false for one matched by address. It
// checks no caller: the imports module allows only admins.
func (s *Service) ImportPerson(ctx context.Context, id uuid.UUID, email, displayName string, disabled bool) (uuid.UUID, bool, error) {
	addr, err := identity.NormalizeEmail(email)
	if err != nil {
		return uuid.UUID{}, false, err
	}
	if u, err := s.store.UserByEmail(ctx, addr); err == nil {
		return u.ID, u.ID == id, nil
	} else if !errors.Is(err, identity.ErrNotFound) {
		return uuid.UUID{}, false, err
	}
	local, _, _ := strings.Cut(addr, "@")
	name, err := identity.CleanName(displayName, local)
	if err != nil {
		return uuid.UUID{}, false, err
	}
	handle := make([]byte, 32)
	if _, err := io.ReadFull(s.kernel.Random(), handle); err != nil {
		return uuid.UUID{}, false, fmt.Errorf("random user handle: %w", err)
	}
	u := identity.User{ID: id, Kind: identity.KindPerson, Email: addr, DisplayName: name, Role: identity.RoleMember, Handle: handle, CreatedAt: s.kernel.Now()}
	err = identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if err := accounts.Insert(ctx, tx, u); err != nil {
			return err
		}
		// Its person claims it with a sign-on that vouches for the address.
		if err := tx.SetClaimable(ctx, u.ID, true); err != nil {
			return err
		}
		if !disabled {
			return nil
		}
		at := s.kernel.Now()
		return tx.SetUserDisabled(ctx, u.ID, &at)
	})
	if err != nil {
		if existing, lookup := s.store.UserByEmail(ctx, addr); lookup == nil { // imported meanwhile
			return existing.ID, existing.ID == id, nil
		}
		return uuid.UUID{}, false, err
	}
	return u.ID, true, nil
}

// ImportBot creates the service account of an imported bot an admin
// confirmed (internal/modules/imports) under id, which the importer derives from
// the bot's key and its run: a member without keys, created by that
// admin. An account of that id is kept, so a step of the run that goes on
// after a crash makes none. It checks no caller.
func (s *Service) ImportBot(ctx context.Context, id uuid.UUID, displayName string, by uuid.UUID) error {
	switch _, err := s.store.UserByID(ctx, id); {
	case err == nil:
		return nil
	case !errors.Is(err, identity.ErrNotFound):
		return err
	}
	// An imported name is cleaned, as a provider's: it must not stop the import.
	name, err := identity.CleanName(displayName, "Bot")
	if err != nil {
		return err
	}
	if _, err := accounts.InsertService(ctx, s.kernel, id, by, name, identity.RoleMember); err != nil {
		if _, lookup := s.store.UserByID(ctx, id); lookup == nil { // made meanwhile
			return nil
		}
		return err
	}
	return nil
}

// ImportTargets are the accounts an admin may map an imported person to
// (importTarget). It checks no caller.
func (s *Service) ImportTargets(ctx context.Context) ([]identity.User, error) {
	users, err := s.store.ListUsers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list accounts: %w", err)
	}
	return slices.DeleteFunc(users, func(u identity.User) bool { return !importTarget(u) }), nil
}

// ImportTargetsOf are those of ids that are ImportTargets, in no order.
// It checks no caller.
func (s *Service) ImportTargetsOf(ctx context.Context, ids []uuid.UUID) ([]identity.User, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	users, err := s.store.UsersByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("look up accounts: %w", err)
	}
	return slices.DeleteFunc(users, func(u identity.User) bool { return !importTarget(u) }), nil
}

// importTarget is an account an imported person may go to: a person,
// enabled or not, who is a member, admin or compliance (not a guest, not a service
// account or assistant).
func importTarget(u identity.User) bool {
	return u.Kind == identity.KindPerson && (u.Role == identity.RoleMember || u.Role == identity.RoleAdmin || u.Role == identity.RoleCompliance)
}

// ImportRemoved makes id a removed account (internal/modules/imports): the
// account of an imported person an admin skipped, or whose address
// identity refuses, under which their messages stay as "Removed account"
// (RemovedAccounts). It holds no address or name. An id that is already
// an account, removed or not, stays as it is. It checks no caller.
func (s *Service) ImportRemoved(ctx context.Context, id uuid.UUID) error {
	switch _, err := s.store.Erased(ctx, id); {
	case err == nil:
		return nil
	case !errors.Is(err, identity.ErrNotFound):
		return err
	}
	handle := make([]byte, 32)
	if _, err := io.ReadFull(s.kernel.Random(), handle); err != nil {
		return fmt.Errorf("random user handle: %w", err)
	}
	at := s.kernel.Now()
	u := identity.User{ID: id, Kind: identity.KindPerson, DisplayName: "Removed account", Role: identity.RoleMember, Handle: handle, CreatedAt: at}
	err := identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if err := tx.InsertUser(ctx, u); err != nil {
			return err
		}
		_, err := tx.EraseUser(ctx, id, at)
		return err
	})
	if err != nil {
		if _, lookup := s.store.Erased(ctx, id); lookup == nil { // made meanwhile
			return nil
		}
		return fmt.Errorf("create removed account: %w", err)
	}
	return nil
}

// AccountsOf are the accounts of ids that exist, of any kind and role,
// enabled or not, in no order: a legal hold's custodians and the authors
// its export names (the holds module). It checks no caller.
func (s *Service) AccountsOf(ctx context.Context, ids []uuid.UUID) ([]identity.User, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	users, err := s.store.UsersByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("look up accounts: %w", err)
	}
	return users, nil
}

// ImportUnclaimed reports whether a person's account has never had a way
// in: no passkey, no sign-on link (usable or not) and no session. Only
// then may an import bring their settings from the source system: an
// archive is the uploading admin's input, and the settings of an account
// its person uses are theirs alone. It checks no caller.
func (s *Service) ImportUnclaimed(ctx context.Context, id uuid.UUID) (bool, error) {
	u, err := s.store.UserByID(ctx, id)
	if err != nil || u.Kind != identity.KindPerson {
		return false, err
	}
	if passkeys, err := s.store.PasskeysOfUser(ctx, id); err != nil || len(passkeys) > 0 {
		return false, err
	}
	if links, err := s.store.SignOnLinksOfUser(ctx, id); err != nil || len(links) > 0 {
		return false, err
	}
	sessions, err := s.store.SessionsOfUser(ctx, id, s.kernel.Now(), time.Time{}) // idle ones too
	return err == nil && len(sessions) == 0, err
}
