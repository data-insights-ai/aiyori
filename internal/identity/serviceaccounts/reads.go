// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package serviceaccounts

import (
	"context"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// ServiceAccount returns a service account, disabled ones too;
// identity.ErrNotFound for any other id, and for a keyless one (a
// workflow's): no webhook is read, set or deleted for it, and none
// delivers what reaches it, so its memberships reach no tool. It checks
// no caller: the integrations module asks it for the account a webhook
// sends for, after checking the caller itself.
func (s *Service) ServiceAccount(ctx context.Context, id uuid.UUID) (identity.User, error) {
	us, err := s.ServiceAccounts(ctx, []uuid.UUID{id})
	if err != nil {
		return identity.User{}, err
	}
	if len(us) == 0 {
		return identity.User{}, identity.ErrNotFound
	}
	return us[0], nil
}

// ServiceAccounts are the service accounts among ids as ServiceAccount
// gives one, in no order, without the ids it would not find: one query
// for the accounts, the keyless and the provisioning connections each,
// so a list of users derives its agents' runtimes without a query per
// account (ADR 0040).
func (s *Service) ServiceAccounts(ctx context.Context, ids []uuid.UUID) ([]identity.User, error) {
	us, err := s.store.UsersByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	us = slices.DeleteFunc(us, func(u identity.User) bool { return u.Kind != identity.KindService })
	if len(us) == 0 {
		return nil, nil
	}
	found := make([]uuid.UUID, len(us))
	for i, u := range us {
		found[i] = u.ID
	}
	keyless, err := s.store.KeylessAmong(ctx, found)
	if err != nil {
		return nil, err
	}
	us = slices.DeleteFunc(us, func(u identity.User) bool { return slices.Contains(keyless, u.ID) })
	// A provisioning connection's account says so: it is never an agent
	// (ADR 0040), whatever webhook it has.
	connections, err := s.store.ProvisioningAccountsAmong(ctx, found)
	if err != nil {
		return nil, err
	}
	for _, c := range connections {
		for i := range us {
			if us[i].ID == c.AccountID {
				us[i].Provisions = &identity.ProviderRef{ID: c.ProviderID, Name: c.ProviderName}
			}
		}
	}
	return us, nil
}

// KeyReads reports whether one of a service account's live keys may read
// the conversation: it carries chat:read and reaches the conversation (no
// channel limit, or one that names it). What an outside tool gets sent
// for the account is what its keys would let it fetch, no more. It checks
// no caller, as ServiceAccount.
func (s *Service) KeyReads(ctx context.Context, accountID, channelID uuid.UUID) (bool, error) {
	keys, err := s.store.APIKeysOfUser(ctx, accountID, s.kernel.Now())
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(keys, func(k identity.APIKey) bool {
		return slices.Contains(k.Scopes, identity.ScopeChatRead) && (k.Channels == nil || slices.Contains(k.Channels, channelID))
	}), nil
}
