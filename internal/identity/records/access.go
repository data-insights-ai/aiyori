// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Access is how an account signs in, for the person's export: the sessions
// and API keys in force, the passkeys and the sign-on links, and the
// person's own service accounts with the keys in force they issued them.
// Tokens, hashes and credentials are left out.
type Access struct {
	Sessions        []identity.Session
	Passkeys        []identity.Passkey
	APIKeys         []identity.APIKey
	SignOnLinks     []identity.SignOnLink
	ServiceAccounts []OwnedAccount
}

// OwnedAccount is one of the person's own service accounts, disabled ones
// too, with its keys in force.
type OwnedAccount struct {
	Account identity.User
	APIKeys []identity.APIKey
}

func (s *Service) accessOf(ctx context.Context, userID uuid.UUID) (Access, error) {
	var out Access
	var err error
	now := s.kernel.Now()
	if out.Sessions, err = s.kernel.LiveSessions(ctx, s.store, userID); err != nil {
		return Access{}, err
	}
	if out.Passkeys, err = s.store.PasskeysOfUser(ctx, userID); err != nil {
		return Access{}, err
	}
	if out.APIKeys, err = s.store.APIKeysOfUser(ctx, userID, now); err != nil {
		return Access{}, err
	}
	if out.SignOnLinks, err = s.store.SignOnLinksOfUser(ctx, userID); err != nil {
		return Access{}, err
	}
	if out.ServiceAccounts, err = s.ownedOf(ctx, userID, now); err != nil {
		return Access{}, err
	}
	for i := range out.Sessions {
		out.Sessions[i].TokenHash = nil
	}
	for i := range out.Passkeys {
		out.Passkeys[i].Credential = identity.Credential{}
	}
	withoutSecrets(out.APIKeys)
	return out, nil
}

// ownedOf is userID's own service accounts with their keys in force.
func (s *Service) ownedOf(ctx context.Context, userID uuid.UUID, now time.Time) ([]OwnedAccount, error) {
	owned, err := s.store.ServiceAccountsOwnedBy(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]OwnedAccount, len(owned))
	for i, u := range owned {
		keys, err := s.store.APIKeysOfUser(ctx, u.ID, now)
		if err != nil {
			return nil, err
		}
		out[i] = OwnedAccount{Account: u, APIKeys: withoutSecrets(keys)}
	}
	return out, nil
}

func withoutSecrets(keys []identity.APIKey) []identity.APIKey {
	for i := range keys {
		keys[i].SecretHash = nil
	}
	return keys
}

// KeptEnded is how long a session, an API key and an invitation are kept
// after they ended: long enough to look into what happened, after which
// only the audit log names them.
const KeptEnded = 90 * 24 * time.Hour

// sweepBatch bounds what one statement of SweepEnded deletes of a kind, so
// the first sweep of an old workspace holds no lock for long.
const sweepBatch = 1000

// SweepEnded deletes the sessions, API keys and invitations that ended
// KeptEnded ago and returns how many. It checks no caller.
func (s *Service) SweepEnded(ctx context.Context) (int, error) {
	before := s.kernel.Now().Add(-KeptEnded)
	idle, all := before.Add(-s.kernel.Settings().IdleTimeout), 0
	for {
		n, err := s.store.DeleteEndedAccess(ctx, before, idle, sweepBatch)
		all += n
		if err != nil || n == 0 {
			return all, err
		}
	}
}
