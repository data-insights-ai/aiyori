// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package provisioning

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
)

// maxExternalID bounds a provider's id for a person, as the table does.
const maxExternalID = 255

// maxTitle bounds a title, as a profile does.
const maxTitle = 100

// normalize checks what the provider sent and returns it as stored.
func normalize(a Account) (Account, error) {
	var err error
	if a.ExternalID, err = normalizeExternal(a.ExternalID); err != nil {
		return Account{}, err
	}
	email, err := identity.NormalizeEmail(a.Email)
	if err != nil {
		return Account{}, fmt.Errorf("%w: userName: an email address", identity.ErrInvalidInput)
	}
	a.Email, a.Title = email, cleanTitle(a.Title)
	return a, nil
}

// normalizeChange is normalize for an account that exists. One that is
// deactivated needs neither an id nor an address: the id stays, and so
// does the address for one that is none, left empty here (leaving).
func normalizeChange(a Account) (Account, error) {
	if a.Active {
		return normalize(a)
	}
	email, err := identity.NormalizeEmail(a.Email)
	if err != nil {
		email = ""
	}
	a.ExternalID, a.Email, a.Title = "", email, cleanTitle(a.Title)
	return a, nil
}

// cleanTitle is a title as stored: cleaned, never refused, as a name is
// (accounts.PersonName, where it is stored). An empty one is none: the
// provider clears what it managed.
func cleanTitle(title *string) *string {
	if title == nil {
		return nil
	}
	t := identity.CleanText(*title, maxTitle)
	if t == "" {
		return nil
	}
	return &t
}

// normalizeExternal checks a provider's id for a person.
func normalizeExternal(raw string) (string, error) {
	id := strings.TrimSpace(raw)
	if id == "" || len(id) > maxExternalID {
		return "", fmt.Errorf("%w: externalId: 1 to %d characters, the provider's id for the person", identity.ErrInvalidInput, maxExternalID)
	}
	return id, nil
}

// Users lists the caller's accounts by q.
func (s *Service) Users(ctx context.Context, q UserQuery) ([]Provisioned, int, error) {
	c, err := s.Caller(ctx, false)
	if err != nil {
		return nil, 0, err
	}
	if q.Email != "" {
		if q.Email, err = identity.NormalizeEmail(q.Email); err != nil {
			return nil, 0, nil // no account has an address that is none
		}
	}
	q.Offset, q.Limit = max(q.Offset, 0), min(max(q.Limit, 0), MaxPage)
	managed, total, err := s.store.ManagedAccounts(ctx, c.ProviderID, q)
	if err != nil {
		return nil, 0, err
	}
	ids := make([]uuid.UUID, len(managed))
	for i, m := range managed {
		ids[i] = m.UserID
	}
	users, err := s.store.UsersByIDs(ctx, ids)
	if err != nil {
		return nil, 0, err
	}
	byID := make(map[uuid.UUID]identity.User, len(users))
	for _, u := range users {
		byID[u.ID] = u
	}
	out := make([]Provisioned, 0, len(managed))
	for _, m := range managed {
		out = append(out, Provisioned{User: byID[m.UserID], Managed: m})
	}
	return out, total, nil
}

// User is one of the caller's accounts; identity.ErrNotFound for any
// other, or one the caller removed.
func (s *Service) User(ctx context.Context, id uuid.UUID) (Provisioned, error) {
	c, err := s.Caller(ctx, false)
	if err != nil {
		return Provisioned{}, err
	}
	return s.provisioned(ctx, s.store, c, id)
}

func (s *Service) provisioned(ctx context.Context, store Store, c identity.ProvisioningAccount, id uuid.UUID) (Provisioned, error) {
	m, err := store.ManagedAccount(ctx, id)
	if err != nil {
		return Provisioned{}, err
	}
	if m.ProviderID != c.ProviderID || m.RemovedAt != nil {
		return Provisioned{}, identity.ErrNotFound
	}
	u, err := store.UserByID(ctx, id)
	if err != nil {
		return Provisioned{}, err
	}
	u.ManagedBy, u.TitleManaged = c.ProviderName, m.TitleManaged
	out := Provisioned{User: u, Managed: m}
	if m.TitleManaged {
		profile, err := store.ProfileOf(ctx, id)
		if err != nil && !errors.Is(err, identity.ErrNotFound) {
			return Provisioned{}, err
		}
		out.Title = profile.Title
	}
	return out, nil
}

// CreateUser creates a member with a link to the caller's provider (its
// id for them as the subject), so they sign in without an invitation,
// and revokes the address's pending invitations. An account the provider
// removed comes back. Any other account with the address is
// identity.ErrConflict until an admin adopts it (Adopt): no account is
// taken over by its address.
func (s *Service) CreateUser(ctx context.Context, a Account) (Provisioned, error) {
	c, err := s.Caller(ctx, true)
	if err != nil {
		return Provisioned{}, err
	}
	if a, err = normalize(a); err != nil {
		return Provisioned{}, err
	}
	provider, err := s.store.SignOnProvider(ctx, c.ProviderID)
	if err != nil {
		return Provisioned{}, err
	}
	user, err := accounts.NewPerson(s.kernel, a.Email, a.DisplayName, identity.RoleMember)
	if err != nil {
		return Provisioned{}, err
	}
	existing, err := s.store.UserByEmail(ctx, a.Email)
	switch {
	case err == nil:
		return s.revive(ctx, c, existing.ID, a)
	case !errors.Is(err, identity.ErrNotFound):
		return Provisioned{}, fmt.Errorf("look up account: %w", err)
	}
	now := s.kernel.Now()
	m := identity.Managed{UserID: user.ID, ProviderID: c.ProviderID, ExternalID: a.ExternalID, CreatedAt: now, UpdatedAt: now}
	var ended accounts.Disabled
	err = identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if err := accounts.Insert(ctx, tx, user); err != nil {
			return taken(err)
		}
		link := identity.SignOnLink{ID: uuid.New(), UserID: user.ID, ProviderID: c.ProviderID, Issuer: provider.Issuer, Subject: a.ExternalID, CreatedAt: now}
		if err := tx.InsertSignOnLink(ctx, link); err != nil {
			return taken(err)
		}
		if err := tx.RevokePendingInvites(ctx, a.Email, now); err != nil {
			return fmt.Errorf("revoke invitations: %w", err)
		}
		if !a.Active {
			m.DisabledByProvider = true
			if ended, err = accounts.DisableIn(ctx, tx, user.ID, now); err != nil {
				return err
			}
		}
		return insertManaged(ctx, tx, m, a.Title)
	})
	if err != nil {
		return Provisioned{}, err
	}
	s.record(ctx, audit.ScimUserCreated, user.ID, map[string]string{"provider": c.ProviderID.String()})
	accounts.Ended(ctx, s.kernel, principal(ctx), ended)
	return s.provisioned(ctx, s.store, c, user.ID)
}

// taken is the SCIM answer to a clash: the address, the provider's id or
// the link is another account's.
func taken(err error) error {
	if errors.Is(err, identity.ErrConflict) || errors.Is(err, identity.ErrSignOnTaken) {
		return fmt.Errorf("%w: userName or externalId: another account has it", identity.ErrConflict)
	}
	return err
}

// revive brings back an account the caller's provider removed, with
// what it sends now; any other account with the address is
// identity.ErrConflict.
func (s *Service) revive(ctx context.Context, c identity.ProvisioningAccount, id uuid.UUID, a Account) (Provisioned, error) {
	m, err := s.store.ManagedAccount(ctx, id)
	switch {
	case errors.Is(err, identity.ErrNotFound):
		return Provisioned{}, fmt.Errorf("%w: userName: an account with this address exists; an admin adopts it for %s first", identity.ErrConflict, c.ProviderName)
	case err != nil:
		return Provisioned{}, err
	case m.ProviderID != c.ProviderID:
		return Provisioned{}, fmt.Errorf("%w: userName: another identity provider manages the account", identity.ErrConflict)
	case m.RemovedAt == nil:
		return Provisioned{}, fmt.Errorf("%w: userName: the account exists", identity.ErrConflict)
	}
	return s.change(ctx, c, id, to(a), !a.Active, true)
}

// UpdateUser sets one of the caller's accounts to a, as a SCIM PUT
// does. active false disables it and ends its sessions; true
// enables it only when the provider disabled it, not when an admin did.
func (s *Service) UpdateUser(ctx context.Context, id uuid.UUID, a Account) (Provisioned, error) {
	c, err := s.Caller(ctx, true)
	if err != nil {
		return Provisioned{}, err
	}
	if a, err = normalizeChange(a); err != nil {
		return Provisioned{}, err
	}
	return s.change(ctx, c, id, to(a), !a.Active, false)
}

// ChangeUser sets one of the caller's accounts to what change makes of it,
// as a SCIM PATCH does; else it is UpdateUser. The account stays locked
// from the read to the write, so of two changes at once neither undoes the
// other.
func (s *Service) ChangeUser(ctx context.Context, id uuid.UUID, change func(Provisioned) (Account, error)) (Provisioned, error) {
	c, err := s.Caller(ctx, true)
	if err != nil {
		return Provisioned{}, err
	}
	return s.change(ctx, c, id, func(p Provisioned) (Account, error) {
		a, err := change(p)
		if err != nil {
			return Account{}, err
		}
		return normalizeChange(a)
	}, true, false)
}

// RemoveUser is SCIM's DELETE: the account is disabled, its sessions
// end, it leaves the provider's groups in the same transaction, and the
// provider no longer finds it. Its data stays until an admin
// erases it.
func (s *Service) RemoveUser(ctx context.Context, id uuid.UUID) error {
	c, err := s.Caller(ctx, true)
	if err != nil {
		return err
	}
	var ended accounts.Disabled
	err = s.locked(ctx, c, id, false, true, func(ctx context.Context, tx Store, p Provisioned) error {
		now := s.kernel.Now()
		m := p.Managed
		if !p.User.Disabled {
			m.DisabledByProvider = true
			if ended, err = disable(ctx, tx, p.User, now); err != nil {
				return err
			}
		}
		m.RemovedAt, m.UpdatedAt = &now, now
		if err := tx.UpdateManagedAccount(ctx, m); err != nil {
			return err
		}
		return s.leaveGroups(ctx, m)
	})
	if err != nil {
		return err
	}
	s.record(ctx, audit.ScimUserRemoved, id, nil)
	accounts.Ended(ctx, s.kernel, principal(ctx), ended)
	return nil
}

func (s *Service) record(ctx context.Context, action audit.Action, userID uuid.UUID, details map[string]string) {
	s.kernel.Record(ctx, principal(ctx), action, identity.UserTarget(userID), details)
}

// insertManaged marks a new account the provider's, with the title it
// sends, which it then manages.
func insertManaged(ctx context.Context, tx Store, m identity.Managed, title *string) error {
	if title != nil {
		m.TitleManaged = true
		if err := tx.ChangeProfile(ctx, m.UserID, people.ProfileChange{Title: title}, m.CreatedAt); err != nil {
			return err
		}
	}
	return taken(tx.InsertManagedAccount(ctx, m))
}
