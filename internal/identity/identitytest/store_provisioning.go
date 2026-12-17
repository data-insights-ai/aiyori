// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identitytest

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/provisioning"
)

var _ provisioning.Store = (*Store)(nil)

// InsertProvisioningAccount implements provisioning.Store, one per
// provider.
func (s *Store) InsertProvisioningAccount(_ context.Context, a identity.ProvisioningAccount) error {
	defer s.lock()()
	for _, other := range s.data.provisioning {
		if other.ProviderID == a.ProviderID {
			return identity.ErrConflict
		}
	}
	s.data.provisioning[a.AccountID] = a
	return nil
}

// ProvisioningAccounts implements provisioning.Store.
func (s *Store) ProvisioningAccounts(context.Context) ([]identity.ProvisioningAccount, error) {
	defer s.lock()()
	out := slices.Collect(maps.Values(s.data.provisioning))
	for i, a := range out {
		out[i].ProviderName = s.data.signOn.providers[a.ProviderID].Name
	}
	slices.SortFunc(out, func(a, b identity.ProvisioningAccount) int { return cmp.Compare(a.ProviderName, b.ProviderName) })
	return out, nil
}

// ProvisioningAccountOf implements provisioning.Store.
func (s *Store) ProvisioningAccountOf(_ context.Context, accountID uuid.UUID) (identity.ProvisioningAccount, error) {
	defer s.lock()()
	a, ok := s.data.provisioning[accountID]
	a.ProviderName = s.data.signOn.providers[a.ProviderID].Name
	return found(a, ok)
}

// ProvisioningAccountsAmong implements serviceaccounts.Store.
func (s *Store) ProvisioningAccountsAmong(_ context.Context, ids []uuid.UUID) ([]identity.ProvisioningAccount, error) {
	defer s.lock()()
	var out []identity.ProvisioningAccount
	for _, id := range ids {
		if a, ok := s.data.provisioning[id]; ok {
			a.ProviderName = s.data.signOn.providers[a.ProviderID].Name
			out = append(out, a)
		}
	}
	return out, nil
}

// ProvisioningAccountsOfProvider implements signon.Store.
func (s *Store) ProvisioningAccountsOfProvider(_ context.Context, providerID uuid.UUID) ([]uuid.UUID, error) {
	defer s.lock()()
	var out []uuid.UUID
	for id, a := range s.data.provisioning {
		if a.ProviderID == providerID {
			out = append(out, id)
		}
	}
	return out, nil
}

// RecordProvisioningSync implements provisioning.Store.
func (s *Store) RecordProvisioningSync(_ context.Context, accountID uuid.UUID, at time.Time, failure *string) error {
	defer s.lock()()
	a, ok := s.data.provisioning[accountID]
	if !ok {
		return nil
	}
	a.LastSyncAt = &at
	if failure != nil {
		a.LastErrorAt, a.LastError = &at, *failure
	}
	s.data.provisioning[accountID] = a
	return nil
}

// DeleteProvisioningAccount implements provisioning.Store.
func (s *Store) DeleteProvisioningAccount(_ context.Context, accountID uuid.UUID) error {
	defer s.lock()()
	if _, ok := s.data.provisioning[accountID]; !ok {
		return identity.ErrNotFound
	}
	delete(s.data.provisioning, accountID)
	return nil
}

// InsertManagedAccount implements provisioning.Store, with the table's
// one account per provider and external id.
func (s *Store) InsertManagedAccount(_ context.Context, m identity.Managed) error {
	defer s.lock()()
	for _, other := range s.data.managed {
		if other.ProviderID == m.ProviderID && other.ExternalID == m.ExternalID || other.UserID == m.UserID {
			return identity.ErrConflict
		}
	}
	s.data.managed[m.UserID] = m
	return nil
}

// ManagedAccount implements provisioning.Store.
func (s *Store) ManagedAccount(_ context.Context, userID uuid.UUID) (identity.Managed, error) {
	defer s.lock()()
	m, ok := s.data.managed[userID]
	return found(m, ok)
}

// UpdateManagedAccount implements provisioning.Store.
func (s *Store) UpdateManagedAccount(_ context.Context, m identity.Managed) error {
	defer s.lock()()
	if _, ok := s.data.managed[m.UserID]; !ok {
		return identity.ErrNotFound
	}
	for _, other := range s.data.managed {
		if other.UserID != m.UserID && other.ProviderID == m.ProviderID && other.ExternalID == m.ExternalID {
			return identity.ErrConflict
		}
	}
	s.data.managed[m.UserID] = m
	return nil
}

// DeleteManagedAccount implements provisioning.Store.
func (s *Store) DeleteManagedAccount(_ context.Context, userID uuid.UUID) error {
	defer s.lock()()
	delete(s.data.managed, userID)
	return nil
}

// ClearDisabledByProvider implements identity.Store.
func (s *Store) ClearDisabledByProvider(_ context.Context, userID uuid.UUID) error {
	defer s.lock()()
	if m, ok := s.data.managed[userID]; ok {
		m.DisabledByProvider = false
		s.data.managed[userID] = m
	}
	return nil
}

// ManagedAccounts implements provisioning.Store, by creation.
func (s *Store) ManagedAccounts(_ context.Context, providerID uuid.UUID, q provisioning.UserQuery) ([]identity.Managed, int, error) {
	defer s.lock()()
	var all []identity.Managed
	for _, m := range s.data.managed {
		u, ok := s.data.users[m.UserID]
		if ok && m.ProviderID == providerID && m.RemovedAt == nil && (q.Email == "" || u.Email == q.Email) && (q.ExternalID == "" || m.ExternalID == q.ExternalID) {
			all = append(all, m)
		}
	}
	slices.SortFunc(all, func(a, b identity.Managed) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), a.UserID.Compare(b.UserID))
	})
	from := min(q.Offset, len(all))
	return all[from:min(from+q.Limit, len(all))], len(all), nil
}

// ManagedOf implements provisioning.Store.
func (s *Store) ManagedOf(_ context.Context, providerID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	defer s.lock()()
	var out []uuid.UUID
	for _, id := range ids {
		if m, ok := s.data.managed[id]; ok && m.ProviderID == providerID && m.RemovedAt == nil {
			out = append(out, id)
		}
	}
	return out, nil
}

// Managers implements identity.Store.
func (s *Store) Managers(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Manager, error) {
	defer s.lock()()
	out := map[uuid.UUID]identity.Manager{}
	for _, id := range ids {
		if m, ok := s.data.managed[id]; ok && m.RemovedAt == nil {
			out[id] = identity.Manager{Provider: s.data.signOn.providers[m.ProviderID].Name, Title: m.TitleManaged}
		}
	}
	return out, nil
}

// SetUserEmail implements provisioning.Store.
func (s *Store) SetUserEmail(_ context.Context, userID uuid.UUID, email string) error {
	defer s.lock()()
	u, ok := s.data.users[userID]
	if !ok {
		return identity.ErrNotFound
	}
	for _, other := range s.data.users {
		if other.ID != userID && other.Email == email {
			return identity.ErrConflict
		}
	}
	u.Email, u.EmailConfirmed = email, false
	s.data.users[userID] = u
	delete(s.data.confirmed, userID)
	return nil
}

// EmailConfirmed implements invitations.Store.
func (s *Store) EmailConfirmed(_ context.Context, userID uuid.UUID) (bool, error) {
	defer s.lock()()
	if _, ok := s.data.users[userID]; !ok {
		return false, identity.ErrNotFound
	}
	_, confirmed := s.data.confirmed[userID]
	return confirmed, nil
}

// ConfirmEmail implements identity.Store.
func (s *Store) ConfirmEmail(_ context.Context, userID uuid.UUID, email string, at time.Time) error {
	defer s.lock()()
	if u, ok := s.data.users[userID]; ok && u.Email == email {
		s.data.confirmed[userID] = at
		u.EmailConfirmed = true
		s.data.users[userID] = u
	}
	return nil
}
