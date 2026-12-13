// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package signon

import (
	"context"
	"fmt"

	"github.com/data-insights-ai/aiyori/internal/audit"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/emergency"
)

// SignOnRules returns the workspace's sign-on rules, for admins.
func (s *Service) SignOnRules(ctx context.Context) (identity.SignOnRules, error) {
	if _, err := s.kernel.RequireAdmin(ctx); err != nil {
		return identity.SignOnRules{}, err
	}
	return s.store.SignOnRules(ctx)
}

// UpdateSignOnRules sets the rules, from an admin's fresh browser session
// (identity.FreshSession).
func (s *Service) UpdateSignOnRules(ctx context.Context, r identity.SignOnRules) (identity.SignOnRules, error) {
	p, err := s.kernel.RequireFreshAdminSession(ctx)
	if err != nil {
		return identity.SignOnRules{}, err
	}
	var ended emergency.Ended
	err = identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if err := s.applyRules(ctx, tx, r, &ended); err != nil {
			return err
		}
		if err := tx.UpdateSignOnRules(ctx, r); err != nil {
			return fmt.Errorf("store the rules: %w", err)
		}
		return identity.EmitToAdmins(ctx, tx, identity.SignOnChanged)
	})
	if err != nil {
		return identity.SignOnRules{}, err
	}
	details := ended.Details()
	details["ssoOnly"] = fmt.Sprint(r.SSOOnly)
	s.kernel.Record(ctx, p, audit.SignOnRulesUpdated, identity.WorkspaceTarget, details)
	ended.Notify(ctx, s.kernel)
	return r, nil
}

// applyRules does in tx what the rules r take effect with, before they
// are stored. Turning "SSO only" on leaves only the emergency accounts'
// and guests' passkeys (emergency.TurnOn), its outcome in ended. Turning
// it off holds the rules first too, the lock order's first step, so
// whoever holds them (emergency.Lock, a registration) reads them as they
// stay until it commits.
func (s *Service) applyRules(ctx context.Context, tx Store, r identity.SignOnRules, ended *emergency.Ended) error {
	if !r.SSOOnly {
		if _, err := tx.LockSignOnRules(ctx); err != nil {
			return fmt.Errorf("lock the sign-on rules: %w", err)
		}
		return nil
	}
	e, err := emergency.TurnOn(ctx, tx, s.kernel.Now())
	*ended = e
	return err
}
