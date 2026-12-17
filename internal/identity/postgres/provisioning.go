// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/identity/provisioning"
	"github.com/data-insights-ai/aiyori/internal/maybe"
)

var _ provisioning.Store = (*Store)(nil)

// InsertProvisioningAccount implements provisioning.Store.
func (s *Store) InsertProvisioningAccount(ctx context.Context, a identity.ProvisioningAccount) error {
	err := s.q(ctx).InsertProvisioningAccount(ctx, gen.InsertProvisioningAccountParams{AccountID: a.AccountID, ProviderID: a.ProviderID, CreatedAt: a.CreatedAt})
	return unique(err, identity.ErrConflict)
}

// ProvisioningAccounts implements provisioning.Store.
func (s *Store) ProvisioningAccounts(ctx context.Context) ([]identity.ProvisioningAccount, error) {
	rows, err := s.q(ctx).ProvisioningAccounts(ctx)
	return mapAll(rows, func(r gen.ProvisioningAccountsRow) identity.ProvisioningAccount {
		return identity.ProvisioningAccount{AccountID: r.AccountID, ProviderID: r.ProviderID, ProviderName: r.ProviderName, CreatedAt: r.CreatedAt,
			LastSyncAt: r.LastSyncAt, LastErrorAt: r.LastErrorAt, LastError: maybe.Value(r.LastError)}
	}), err
}

// ProvisioningAccountOf implements provisioning.Store.
func (s *Store) ProvisioningAccountOf(ctx context.Context, accountID uuid.UUID) (identity.ProvisioningAccount, error) {
	r, err := s.q(ctx).ProvisioningAccountOf(ctx, accountID)
	if err != nil {
		return identity.ProvisioningAccount{}, notFound(err)
	}
	return identity.ProvisioningAccount{AccountID: r.AccountID, ProviderID: r.ProviderID, ProviderName: r.ProviderName, CreatedAt: r.CreatedAt,
		LastSyncAt: r.LastSyncAt, LastErrorAt: r.LastErrorAt, LastError: maybe.Value(r.LastError)}, nil
}

// ProvisioningAccountsAmong implements serviceaccounts.Store.
func (s *Store) ProvisioningAccountsAmong(ctx context.Context, ids []uuid.UUID) ([]identity.ProvisioningAccount, error) {
	rows, err := s.q(ctx).ProvisioningAccountsAmong(ctx, ids)
	return mapAll(rows, func(r gen.ProvisioningAccountsAmongRow) identity.ProvisioningAccount {
		return identity.ProvisioningAccount{AccountID: r.AccountID, ProviderID: r.ProviderID, ProviderName: r.ProviderName, CreatedAt: r.CreatedAt,
			LastSyncAt: r.LastSyncAt, LastErrorAt: r.LastErrorAt, LastError: maybe.Value(r.LastError)}
	}), err
}

// RecordProvisioningSync implements provisioning.Store.
func (s *Store) RecordProvisioningSync(ctx context.Context, accountID uuid.UUID, at time.Time, failure *string) error {
	return s.q(ctx).RecordProvisioningSync(ctx, gen.RecordProvisioningSyncParams{AccountID: accountID, At: &at, Error: failure})
}

// DeleteProvisioningAccount implements provisioning.Store.
func (s *Store) DeleteProvisioningAccount(ctx context.Context, accountID uuid.UUID) error {
	rows, err := s.q(ctx).DeleteProvisioningAccount(ctx, accountID)
	return one(rows, err, identity.ErrNotFound)
}

// InsertManagedAccount implements provisioning.Store; identity.ErrConflict
// when the provider manages another account with the external id.
func (s *Store) InsertManagedAccount(ctx context.Context, m identity.Managed) error {
	err := s.q(ctx).InsertManagedAccount(ctx, gen.InsertManagedAccountParams{
		UserID: m.UserID, ProviderID: m.ProviderID, ExternalID: m.ExternalID, DisabledByProvider: m.DisabledByProvider,
		CreatedAt: m.CreatedAt, TitleManaged: m.TitleManaged,
	})
	return unique(err, identity.ErrConflict)
}

// ManagedAccount implements provisioning.Store.
func (s *Store) ManagedAccount(ctx context.Context, userID uuid.UUID) (identity.Managed, error) {
	m, err := s.q(ctx).ManagedAccount(ctx, userID)
	if err != nil {
		return identity.Managed{}, notFound(err)
	}
	return toManaged(m), nil
}

// UpdateManagedAccount implements provisioning.Store.
func (s *Store) UpdateManagedAccount(ctx context.Context, m identity.Managed) error {
	rows, err := s.q(ctx).UpdateManagedAccount(ctx, gen.UpdateManagedAccountParams{
		UserID: m.UserID, ExternalID: m.ExternalID, DisabledByProvider: m.DisabledByProvider,
		RemovedAt: m.RemovedAt, UpdatedAt: m.UpdatedAt, TitleManaged: m.TitleManaged,
	})
	return one(rows, unique(err, identity.ErrConflict), identity.ErrNotFound)
}

// ManagedAccounts implements provisioning.Store.
func (s *Store) ManagedAccounts(ctx context.Context, providerID uuid.UUID, q provisioning.UserQuery) ([]identity.Managed, int, error) {
	rows, err := s.q(ctx).ManagedAccountsPage(ctx, gen.ManagedAccountsPageParams{
		ProviderID: providerID, Email: optionalText(q.Email), ExternalID: optionalText(q.ExternalID),
		Skip: safecast.IntToInt32(q.Offset), Take: safecast.IntToInt32(q.Limit),
	})
	if err != nil {
		return nil, 0, err
	}
	total := 0
	out := make([]identity.Managed, len(rows))
	for i, r := range rows {
		total = int(r.Total)
		out[i] = identity.Managed{UserID: r.UserID, ProviderID: r.ProviderID, ExternalID: r.ExternalID, DisabledByProvider: r.DisabledByProvider,
			RemovedAt: r.RemovedAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, TitleManaged: r.TitleManaged}
	}
	return out, total, nil
}

// ManagedOf implements provisioning.Store.
func (s *Store) ManagedOf(ctx context.Context, providerID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	return s.q(ctx).ManagedOf(ctx, gen.ManagedOfParams{ProviderID: providerID, Ids: ids})
}

// Managers implements identity.Store.
func (s *Store) Managers(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Manager, error) {
	rows, err := s.q(ctx).Managers(ctx, ids)
	out := make(map[uuid.UUID]identity.Manager, len(rows))
	for _, r := range rows {
		out[r.UserID] = identity.Manager{Provider: r.ProviderName, Title: r.TitleManaged}
	}
	return out, err
}

// SetUserEmail implements provisioning.Store; identity.ErrConflict when
// another account has the address.
func (s *Store) SetUserEmail(ctx context.Context, userID uuid.UUID, email string) error {
	rows, err := s.q(ctx).SetUserEmail(ctx, gen.SetUserEmailParams{ID: userID, Email: &email})
	return one(rows, unique(err, identity.ErrConflict), identity.ErrNotFound)
}

// EmailConfirmed implements invitations.Store.
func (s *Store) EmailConfirmed(ctx context.Context, userID uuid.UUID) (bool, error) {
	confirmed, err := s.q(ctx).EmailConfirmed(ctx, userID)
	return confirmed, notFound(err)
}

func toManaged(m gen.IdentityManagedAccount) identity.Managed {
	return identity.Managed{UserID: m.UserID, ProviderID: m.ProviderID, ExternalID: m.ExternalID, DisabledByProvider: m.DisabledByProvider,
		RemovedAt: m.RemovedAt, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt, TitleManaged: m.TitleManaged}
}

func optionalText(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// ProvisioningAccountsOfProvider implements signon.Store.
func (s *Store) ProvisioningAccountsOfProvider(ctx context.Context, providerID uuid.UUID) ([]uuid.UUID, error) {
	return s.q(ctx).ProvisioningAccountsOfProvider(ctx, providerID)
}

// DeleteManagedAccount implements provisioning.Store.
func (s *Store) DeleteManagedAccount(ctx context.Context, userID uuid.UUID) error {
	return s.q(ctx).DeleteManagedAccount(ctx, userID)
}

// ClearDisabledByProvider implements identity.Store.
func (s *Store) ClearDisabledByProvider(ctx context.Context, userID uuid.UUID) error {
	return s.q(ctx).ClearDisabledByProvider(ctx, userID)
}

// ConfirmEmail implements identity.Store.
func (s *Store) ConfirmEmail(ctx context.Context, userID uuid.UUID, email string, at time.Time) error {
	return s.q(ctx).ConfirmEmail(ctx, gen.ConfirmEmailParams{ID: userID, EmailConfirmedAt: &at, Email: &email})
}
