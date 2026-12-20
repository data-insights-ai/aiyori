// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package serviceaccounts

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/keys"
)

// RunKey is what a skill's script gets a key for, after the person who
// asked said yes (docs/explanation/agent-tools.md): their account, the API key they asked with
// (zero for a browser session), the channel of the run, and when the run
// ends at the latest.
type RunKey struct {
	RunID      uuid.UUID
	PersonID   uuid.UUID
	AskerKeyID uuid.UUID
	ChannelID  uuid.UUID
	ExpiresAt  time.Time
}

// readSuffix ends the scopes of the read operations of a tag (ADR 0009).
const readSuffix = ":read"

// IssueRunKey makes the key of one script's run: the person's own, with
// the read scopes only, of those the key they asked with has when they
// asked with one (ADR 0009), limited to the run's channel, expiring at
// r.ExpiresAt, and audited like any key. The account must be an enabled
// person who reads the channel. It checks no caller: the api's internal
// route for the work role calls it, once the person agreed.
func (s *Service) IssueRunKey(ctx context.Context, r RunKey) (identity.IssuedAPIKey, error) {
	owner, err := s.store.UserByID(ctx, r.PersonID)
	switch {
	case errors.Is(err, identity.ErrNotFound) || err == nil && (owner.Disabled || owner.Kind != identity.KindPerson):
		return identity.IssuedAPIKey{}, identity.ErrNotFound
	case err != nil:
		return identity.IssuedAPIKey{}, fmt.Errorf("look up account: %w", err)
	case r.RunID == (uuid.UUID{}):
		return identity.IssuedAPIKey{}, fmt.Errorf("%w: a run key names its run", identity.ErrInvalidInput)
	}
	scopes, err := s.runScopes(ctx, owner, r)
	if err != nil {
		return identity.IssuedAPIKey{}, err
	}
	return keys.IssueRun(ctx, s.kernel, owner, identity.NewAPIKey{
		Name: "run " + r.RunID.String(), Scopes: scopes, Channels: []uuid.UUID{r.ChannelID}, ExpiresAt: &r.ExpiresAt,
	}, r.RunID)
}

// runScopes are the read scopes owner may carry, but a provisioning
// connection's own, and, when they asked
// with an API key, that key has too. A key revoked or expired since, or
// one that does not reach the run's channel, gives none: ErrNotFound.
func (s *Service) runScopes(ctx context.Context, owner identity.User, r RunKey) ([]string, error) {
	allows := func(string) bool { return true }
	if r.AskerKeyID != (uuid.UUID{}) {
		key, err := s.store.APIKeyByID(ctx, r.AskerKeyID)
		switch {
		case errors.Is(err, identity.ErrNotFound):
			return nil, identity.ErrNotFound
		case err != nil:
			return nil, fmt.Errorf("look up the asker's key: %w", err)
		case key.UserID != owner.ID || key.Revoked || !s.kernel.Now().Before(key.ExpiresAt),
			key.Channels != nil && !slices.Contains(key.Channels, r.ChannelID):
			return nil, identity.ErrNotFound
		}
		allows = func(scope string) bool { return slices.Contains(key.Scopes, scope) }
	}
	var scopes []string
	for _, scope := range s.kernel.Settings().Scopes {
		if strings.HasSuffix(scope, readSuffix) && s.kernel.Settings().MayCarry(scope, owner.Role) && !s.kernel.Settings().Provisioning(scope) && allows(scope) {
			scopes = append(scopes, scope)
		}
	}
	return scopes, nil
}

// DeleteRunKey deletes the key of a run that ended, if it has one, and
// ends its realtime connections. It checks no caller.
func (s *Service) DeleteRunKey(ctx context.Context, runID uuid.UUID) error {
	key, err := s.store.DeleteRunKey(ctx, runID)
	if errors.Is(err, identity.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("delete run key: %w", err)
	}
	s.runKeyGone(ctx, key)
	return nil
}

// DeleteExpiredRunKeys deletes the keys of runs whose time ended, those of
// runs that crashed among them, and returns how many; the api's sweep runs
// it. It checks no caller.
func (s *Service) DeleteExpiredRunKeys(ctx context.Context) (int, error) {
	keys, err := s.store.DeleteExpiredRunKeys(ctx, s.kernel.Now())
	if err != nil {
		return 0, fmt.Errorf("delete expired run keys: %w", err)
	}
	for _, key := range keys {
		s.runKeyGone(ctx, key)
	}
	return len(keys), nil
}

// runKeyGone audits a deleted run key as revoked, by its owner, and ends
// its connections.
func (s *Service) runKeyGone(ctx context.Context, key identity.APIKey) {
	details := map[string]string{"owner": key.UserID.String()}
	if key.RunID != nil {
		details["run"] = key.RunID.String()
	}
	s.kernel.Record(ctx, identity.Principal{UserID: key.UserID}, audit.APIKeyRevoked, identity.KeyTarget(key.ID), details)
	s.kernel.KeyRevoked(ctx, key.UserID)
}
