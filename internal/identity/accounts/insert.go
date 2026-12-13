// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package accounts

import (
	"context"
	"fmt"
	"io"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Insert creates a new person's account in tx and announces it there
// (account.created): the directory lists them and chat joins them to the
// default channels. Every way in (a passkey registration, an invitation
// or a listed domain through single sign-on, a demo visit, an import)
// goes through it; it opens no transaction.
func Insert(ctx context.Context, tx identity.Store, user identity.User) error {
	if err := tx.InsertUser(ctx, user); err != nil {
		return fmt.Errorf("create account: %w", err)
	}
	return tx.Emit(ctx, identity.AccountCreatedEvent(user.ID))
}

// InsertService creates a service account named name, by by.
func InsertService(ctx context.Context, k identity.Kernel, id, by uuid.UUID, name string, role identity.Role) (identity.User, error) {
	u, err := NewServiceAccount(k, id, by, name, role)
	if err != nil {
		return identity.User{}, err
	}
	if err := k.Store().InsertUser(ctx, u); err != nil {
		return identity.User{}, fmt.Errorf("create service account: %w", err)
	}
	return u, nil
}

// NewServiceAccount is a service account named name, by by, for a caller
// that inserts it in its own transaction.
func NewServiceAccount(k identity.Kernel, id, by uuid.UUID, name string, role identity.Role) (identity.User, error) {
	// The handle is never used (no passkeys); the column wants a unique one.
	handle, err := randomHandle(k)
	return identity.User{ID: id, Kind: identity.KindService, DisplayName: name, Role: role, Handle: handle, CreatedAt: k.Now(), CreatedBy: &by}, err
}

// NewPerson is a new person's account with email and role, named name or,
// without one, by the address's local part, for a caller that inserts it
// (Insert).
func NewPerson(k identity.Kernel, email, name string, role identity.Role) (identity.User, error) {
	name, err := PersonName(email, name)
	if err != nil {
		return identity.User{}, err
	}
	handle, err := randomHandle(k)
	return identity.User{ID: uuid.New(), Kind: identity.KindPerson, Email: email, DisplayName: name, Role: role, Handle: handle, CreatedAt: k.Now()}, err
}

// PersonName is the name a person gets from an identity provider: name
// cleaned (identity.CleanName), or without anything visible the
// address's local part, so a provider's name never stops a sign-in or a
// change it makes.
func PersonName(email, name string) (string, error) {
	local, _, _ := strings.Cut(email, "@")
	return identity.CleanName(name, local)
}

// randomHandle is a new WebAuthn user handle.
func randomHandle(k identity.Kernel) ([]byte, error) {
	handle := make([]byte, 32)
	if _, err := io.ReadFull(k.Random(), handle); err != nil {
		return nil, fmt.Errorf("random user handle: %w", err)
	}
	return handle, nil
}
