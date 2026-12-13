// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package keys

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// CreateMyAPIKey issues a key for the caller with a notice to them
// (identity.NoticeAPIKeyCreated).
// Keys come only from a browser session signed in within
// identity.FreshSession: a key that could mint keys would survive its own
// revocation, and a session left open on a shared computer could mint one.
func (s *Service) CreateMyAPIKey(ctx context.Context, req identity.NewAPIKey) (identity.IssuedAPIKey, error) {
	p, err := s.kernel.RequireFreshSession(ctx)
	if err != nil {
		return identity.IssuedAPIKey{}, err
	}
	return issue(ctx, s.kernel, issuance{by: p, owner: identity.User{ID: p.UserID, Role: p.Role}, req: req, kind: ownKey, told: true})
}

// MyAPIKeys lists the caller's live keys.
func (s *Service) MyAPIKeys(ctx context.Context) ([]identity.APIKey, error) {
	p, err := s.kernel.RequireSession(ctx)
	if err != nil {
		return nil, err
	}
	return s.store.APIKeysOfUser(ctx, p.UserID, s.kernel.Now())
}

// RevokeMyAPIKey revokes one of the caller's keys.
func (s *Service) RevokeMyAPIKey(ctx context.Context, id uuid.UUID) error {
	p, err := s.kernel.RequireSession(ctx)
	if err != nil {
		return err
	}
	return Revoke(ctx, s.kernel, p, id, p.UserID)
}
