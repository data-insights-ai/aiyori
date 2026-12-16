// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package serviceaccounts

import (
	"context"
	"errors"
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
	u, err := s.store.UserByID(ctx, id)
	if err != nil {
		return identity.User{}, err
	}
	if u.Kind != identity.KindService {
		return identity.User{}, identity.ErrNotFound
	}
	keyless, err := s.store.Keyless(ctx, id)
	if err != nil {
		return identity.User{}, err
	}
	if keyless {
		return identity.User{}, identity.ErrNotFound
	}
	// A provisioning connection's account says so: it is never an agent
	// (ADR 0040), whatever webhook it has.
	c, err := s.store.ProvisioningAccountOf(ctx, id)
	switch {
	case err == nil:
		u.Provisions = &identity.ProviderRef{ID: c.ProviderID, Name: c.ProviderName}
	case !errors.Is(err, identity.ErrNotFound):
		return identity.User{}, err
	}
	return u, nil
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
