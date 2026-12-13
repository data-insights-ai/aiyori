// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identitytest

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// IntegrationAccounts creates the service accounts of integrations and
// meeting feeds in memory and calls Created with each, so a test can make
// it an active chat account, and Disabled with each it disables.
type IntegrationAccounts struct {
	Created  func(identity.User)
	Disabled func(uuid.UUID)
}

// DisableIntegrationAccount answers as identity.Service does.
func (a IntegrationAccounts) DisableIntegrationAccount(_ context.Context, id uuid.UUID) error {
	if a.Disabled != nil {
		a.Disabled(id)
	}
	return nil
}

// CreateIntegrationAccount answers as identity.Service does: a service
// account created by the caller.
func (a IntegrationAccounts) CreateIntegrationAccount(ctx context.Context, name string) (identity.User, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.User{}, err
	}
	u := identity.User{ID: uuid.NewV7(), Kind: identity.KindService, DisplayName: name, Role: identity.RoleMember, CreatedBy: &p.UserID, CreatedAt: time.Now()}
	if a.Created != nil {
		a.Created(u)
	}
	return u, nil
}

// ServiceAccounts is IntegrationAccounts that also knows the service
// accounts in Users, as the integrations module asks for the account a
// webhook sends for, and the conversations one of each account's API
// keys reads (Reads). AdminsCreate, when it points to true, is a
// workspace that lets only admins create service accounts.
type ServiceAccounts struct {
	IntegrationAccounts
	Users        map[uuid.UUID]identity.User
	Reads        map[uuid.UUID][]uuid.UUID
	AdminsCreate *bool
}

// ServiceAccount answers as identity's serviceaccounts.Service does.
func (a ServiceAccounts) ServiceAccount(_ context.Context, id uuid.UUID) (identity.User, error) {
	u, ok := a.Users[id]
	if !ok || u.Kind != identity.KindService {
		return identity.User{}, identity.ErrNotFound
	}
	return u, nil
}

// KeyReads answers as identity's serviceaccounts.Service does.
func (a ServiceAccounts) KeyReads(_ context.Context, accountID, channelID uuid.UUID) (bool, error) {
	return slices.Contains(a.Reads[accountID], channelID), nil
}

// MayChangeWebhook answers as identity's serviceaccounts.Service does,
// with every browser session fresh: no API key, and for a person's
// account its owner, no guest, while the workspace lets them create one.
func (a ServiceAccounts) MayChangeWebhook(ctx context.Context, accountID uuid.UUID) error {
	p, err := identity.PrincipalFrom(ctx)
	switch {
	case err != nil:
		return err
	case p.ViaKey():
		return identity.ErrSignInAgain
	}
	u := a.Users[accountID]
	switch {
	case u.OwnerID == nil:
		return nil
	case *u.OwnerID != p.UserID, p.Guest(), a.AdminsCreate != nil && *a.AdminsCreate && !p.ActsAsAdmin():
		return identity.ErrForbidden
	}
	return nil
}
