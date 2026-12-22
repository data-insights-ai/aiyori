// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package provisioning

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
	"github.com/data-insights-ai/aiyori/internal/identity/keys"
)

// Connection is a provider's provisioning as the admins see it: its
// service account and state, and when its key ends (nil once revoked).
type Connection struct {
	identity.ProvisioningAccount
	KeyExpiresAt *time.Time
}

// Connected is a connection with its new key, shown once.
type Connected struct {
	Connection
	Token string
}

// Connections lists every provider's provisioning, for admins.
func (s *Service) Connections(ctx context.Context) ([]Connection, error) {
	if _, err := s.kernel.RequireAdmin(ctx); err != nil {
		return nil, err
	}
	all, err := s.store.ProvisioningAccounts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Connection, len(all))
	for i, a := range all {
		if out[i], err = s.withKey(ctx, a); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Service) withKey(ctx context.Context, a identity.ProvisioningAccount) (Connection, error) {
	live, err := s.store.APIKeysOfUser(ctx, a.AccountID, s.kernel.Now())
	if err != nil {
		return Connection{}, fmt.Errorf("list the connection's key: %w", err)
	}
	c := Connection{ProvisioningAccount: a}
	if len(live) > 0 {
		c.KeyExpiresAt = &live[0].ExpiresAt
	}
	return c, nil
}

// Connect creates a provider's provisioning: a service account "SCIM:
// <provider>" and its key, with the scim scopes for the longest a key
// may last, shown once. Only admins may, from a fresh browser session (docs/explanation/provisioning.md); identity.ErrConflict when the provider has one.
func (s *Service) Connect(ctx context.Context, providerID uuid.UUID) (Connected, error) {
	p, err := s.kernel.RequireFreshAdminSession(ctx)
	if err != nil {
		return Connected{}, err
	}
	provider, err := s.store.SignOnProvider(ctx, providerID)
	if err != nil {
		return Connected{}, err
	}
	// Cut by characters after cleaning: a cut by bytes could strand a
	// joiner or a virama, which no account's name may end with.
	name := identity.CleanText("SCIM: "+provider.Name, 100)
	account, err := accounts.NewServiceAccount(s.kernel, uuid.New(), p.UserID, name, identity.RoleMember)
	if err != nil {
		return Connected{}, err
	}
	key, err := s.newKey(ctx, p, account.ID)
	if err != nil {
		return Connected{}, err
	}
	a := identity.ProvisioningAccount{AccountID: account.ID, ProviderID: providerID, ProviderName: provider.Name, CreatedAt: s.kernel.Now()}
	err = identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if err := tx.InsertUser(ctx, account); err != nil {
			return fmt.Errorf("create the service account: %w", err)
		}
		if err := tx.InsertProvisioningAccount(ctx, a); err != nil {
			if errors.Is(err, identity.ErrConflict) {
				return fmt.Errorf("%w: providerId: %s has a connection; rotate its token instead", identity.ErrConflict, provider.Name)
			}
			return err
		}
		if err := tx.InsertAPIKey(ctx, key.Key); err != nil {
			return err
		}
		return identity.EmitToAdmins(ctx, tx, identity.SignOnChanged)
	})
	if err != nil {
		return Connected{}, err
	}
	s.kernel.Record(ctx, p, audit.ServiceAccountCreated, identity.UserTarget(account.ID), map[string]string{"role": string(identity.RoleMember)})
	s.kernel.Record(ctx, p, audit.APIKeyCreated, identity.KeyTarget(key.Key.ID), identity.KeyDetails(key.Key))
	s.kernel.Record(ctx, p, audit.ScimConnectionCreated, providerTarget(providerID), map[string]string{"account": account.ID.String()})
	return connected(a, key), nil
}

// newKey is the connection's key, by p, for the longest a key may last.
func (s *Service) newKey(ctx context.Context, p identity.Principal, account uuid.UUID) (identity.IssuedAPIKey, error) {
	ends := s.kernel.Now().Add(s.kernel.Settings().MaxAPIKeyLifetime)
	return keys.PrepareConnection(ctx, s.kernel, p, identity.User{ID: account, Role: identity.RoleMember},
		identity.NewAPIKey{Name: "SCIM", Scopes: []string{identity.ScopeScimRead, identity.ScopeScimWrite}, ExpiresAt: &ends})
}

// RotateToken replaces the connection's key with a new one, shown once;
// the old one stops at once. Only admins may, from a fresh browser session.
func (s *Service) RotateToken(ctx context.Context, providerID uuid.UUID) (Connected, error) {
	p, err := s.kernel.RequireFreshAdminSession(ctx)
	if err != nil {
		return Connected{}, err
	}
	a, err := s.connectionOf(ctx, providerID)
	if err != nil {
		return Connected{}, err
	}
	key, err := s.newKey(ctx, p, a.AccountID)
	if err != nil {
		return Connected{}, err
	}
	err = identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if _, err := identity.RevokeAPIKeys(ctx, tx, a.AccountID, identity.KindService, s.kernel.Now()); err != nil {
			return err
		}
		if err := tx.InsertAPIKey(ctx, key.Key); err != nil {
			return err
		}
		return identity.EmitToAdmins(ctx, tx, identity.SignOnChanged)
	})
	if err != nil {
		return Connected{}, err
	}
	s.kernel.KeyRevoked(ctx, a.AccountID)
	s.kernel.Record(ctx, p, audit.APIKeyCreated, identity.KeyTarget(key.Key.ID), identity.KeyDetails(key.Key))
	s.kernel.Record(ctx, p, audit.ScimTokenRotated, providerTarget(providerID), map[string]string{"account": a.AccountID.String()})
	return connected(a, key), nil
}

// Disconnect removes a provider's provisioning: its service account is
// disabled and its key revoked. The accounts it created stay as they
// are, managed by it, until the provider is removed. Admins may, with
// an admin key too.
func (s *Service) Disconnect(ctx context.Context, providerID uuid.UUID) error {
	p, err := s.kernel.RequireAdmin(ctx)
	if err != nil {
		return err
	}
	a, err := s.connectionOf(ctx, providerID)
	if err != nil {
		return err
	}
	var ended accounts.Disabled
	err = identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if err := tx.DeleteProvisioningAccount(ctx, a.AccountID); err != nil {
			return err
		}
		if ended, err = accounts.DisableIn(ctx, tx, a.AccountID, s.kernel.Now()); err != nil {
			return err
		}
		return identity.EmitToAdmins(ctx, tx, identity.SignOnChanged)
	})
	if err != nil {
		return err
	}
	s.kernel.Record(ctx, p, audit.UserDisabled, identity.UserTarget(a.AccountID), nil)
	accounts.Ended(ctx, s.kernel, p, ended)
	s.kernel.Record(ctx, p, audit.ScimConnectionDeleted, providerTarget(providerID), map[string]string{"account": a.AccountID.String()})
	return nil
}

// connected is a's connection with its new key.
func connected(a identity.ProvisioningAccount, key identity.IssuedAPIKey) Connected {
	return Connected{ProvisioningAccount: a, KeyExpiresAt: &key.Key.ExpiresAt, Token: key.Token}
}

func (s *Service) connectionOf(ctx context.Context, providerID uuid.UUID) (identity.ProvisioningAccount, error) {
	all, err := s.store.ProvisioningAccounts(ctx)
	if err != nil {
		return identity.ProvisioningAccount{}, err
	}
	i := slices.IndexFunc(all, func(a identity.ProvisioningAccount) bool { return a.ProviderID == providerID })
	if i < 0 {
		return identity.ProvisioningAccount{}, identity.ErrNotFound
	}
	return all[i], nil
}

func providerTarget(id uuid.UUID) string { return "sign-on-providers/" + id.String() }
