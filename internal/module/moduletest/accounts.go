// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package moduletest

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Accounts is identity's answer to the modules that act for a person later (reminders, scheduled messages, the assistants' tasks): which accounts are
// enabled, which are admins, and which API keys still work, with their
// scopes. A key that is not in Keys is revoked or expired.
type Accounts struct {
	Enabled map[uuid.UUID]bool
	Admins  map[uuid.UUID]bool
	Keys    map[uuid.UUID][]string
	// Assistants are the assistant accounts by id, with their owner (the
	// zero UUID for the organization's).
	Assistants map[uuid.UUID]uuid.UUID
	// ServiceAccounts are the people's own service accounts by id, with
	// their owner.
	ServiceAccounts map[uuid.UUID]uuid.UUID
	// AdminsCreate is a workspace that lets only admins create service
	// accounts, so an owner who is none no longer uses theirs.
	AdminsCreate bool
}

// NewAccounts returns accounts with the given ones enabled and no keys.
func NewAccounts(enabled ...uuid.UUID) Accounts {
	a := Accounts{
		Enabled: map[uuid.UUID]bool{}, Admins: map[uuid.UUID]bool{}, Keys: map[uuid.UUID][]string{},
		Assistants: map[uuid.UUID]uuid.UUID{}, ServiceAccounts: map[uuid.UUID]uuid.UUID{},
	}
	for _, id := range enabled {
		a.Enabled[id] = true
	}
	return a
}

// PrincipalOf answers identity.Service.PrincipalOf.
func (a Accounts) PrincipalOf(_ context.Context, userID, keyID uuid.UUID) (identity.Principal, error) {
	if !a.Enabled[userID] {
		return identity.Principal{}, identity.ErrNotFound
	}
	p := identity.Principal{UserID: userID, Role: a.role(userID)}
	if keyID == (uuid.UUID{}) {
		return p, nil
	}
	scopes, ok := a.Keys[keyID]
	if !ok {
		return identity.Principal{}, identity.ErrUnauthenticated
	}
	p.KeyID, p.Scopes = keyID, scopes
	return p, nil
}

func (a Accounts) role(id uuid.UUID) identity.Role {
	if a.Admins[id] {
		return identity.RoleAdmin
	}
	return identity.RoleMember
}

// AssistantAccount answers identity.Service.AssistantAccount.
func (a Accounts) AssistantAccount(_ context.Context, id uuid.UUID) (identity.User, error) {
	owner, ok := a.Assistants[id]
	if !ok {
		return identity.User{}, identity.ErrNotFound
	}
	u := identity.User{ID: id, Kind: identity.KindAssistant, Disabled: !a.Enabled[id]}
	if owner != (uuid.UUID{}) {
		u.OwnerID = &owner
	}
	return u, nil
}

// Me answers identity.Service.Me: the caller's kind and owner.
func (a Accounts) Me(ctx context.Context) (identity.User, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.User{}, err
	}
	u := identity.User{ID: p.UserID, Kind: identity.KindPerson, Role: a.role(p.UserID), Disabled: !a.Enabled[p.UserID]}
	if owner, ok := a.ServiceAccounts[p.UserID]; ok {
		u.Kind, u.OwnerID = identity.KindService, &owner
	}
	if owner, ok := a.Assistants[p.UserID]; ok {
		u.Kind = identity.KindAssistant
		if owner != (uuid.UUID{}) {
			u.OwnerID = &owner
		}
	}
	return u, nil
}

// MayUseOwn answers serviceaccounts.Service.MayUseOwn: the caller owns
// the enabled account, and the workspace lets them create one.
func (a Accounts) MayUseOwn(ctx context.Context, accountID uuid.UUID) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	switch owner, ok := a.ServiceAccounts[accountID]; {
	case !ok || owner != p.UserID, a.AdminsCreate && !a.Admins[p.UserID]:
		return identity.ErrForbidden
	case !a.Enabled[accountID]:
		return identity.ErrConflict
	}
	return nil
}
