// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package visitors

import (
	"context"
	"fmt"
	"io"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
	"github.com/data-insights-ai/aiyori/internal/identity/keys"
)

// DemoPersonaAccount is one of the fixed, fictional authors of the demo's seed.
// Their ids are fixed, so they are the same after every reset.
type DemoPersonaAccount struct {
	ID          uuid.UUID
	Email       string
	DisplayName string
	Role        identity.Role
}

// DemoPersonas are the seed's authors in their order: one admin, who sets
// the workspace up, and members.
var DemoPersonas = []DemoPersonaAccount{
	{ID: uuid.MustParse("6a1d0e5c-3d1f-4c39-9a52-000000000001"), Email: "kim@demo.example.org", DisplayName: "Kim Example", Role: identity.RoleAdmin},
	{ID: uuid.MustParse("6a1d0e5c-3d1f-4c39-9a52-000000000002"), Email: "sam@demo.example.org", DisplayName: "Sam Example", Role: identity.RoleMember},
	{ID: uuid.MustParse("6a1d0e5c-3d1f-4c39-9a52-000000000003"), Email: "jo@demo.example.org", DisplayName: "Jo Example", Role: identity.RoleMember},
	{ID: uuid.MustParse("6a1d0e5c-3d1f-4c39-9a52-000000000004"), Email: "alex@demo.example.org", DisplayName: "Alex Example", Role: identity.RoleMember},
}

// DemoCredential is a persona's key for one run of the seed.
type DemoCredential struct {
	Persona DemoPersonaAccount
	KeyID   uuid.UUID
	Token   string
}

// MintDemoPersonaKeys creates the personas that are missing and gives
// each a key with every scope its role may hold but a provisioning
// connection's own, ending at until: the
// demo reset hands them to the seed and deletes them afterwards. Only the
// reset calls it, as the schema owner, on a demo database (CheckDemo); it
// checks no caller.
func (s *Service) MintDemoPersonaKeys(ctx context.Context, until time.Time) ([]DemoCredential, error) {
	if err := s.createPersonas(ctx); err != nil {
		return nil, err
	}
	out := make([]DemoCredential, 0, len(DemoPersonas))
	for _, p := range DemoPersonas {
		settings := s.kernel.Settings()
		scopes := slices.DeleteFunc(slices.Clone(settings.Scopes), func(sc string) bool {
			return !settings.MayCarry(sc, p.Role) || settings.Provisioning(sc)
		})
		issued, err := keys.Issue(ctx, s.kernel, identity.Principal{UserID: p.ID}, identity.User{ID: p.ID, Role: p.Role},
			identity.NewAPIKey{Name: "Demo seed", Scopes: scopes, ExpiresAt: &until})
		if err != nil {
			return nil, err
		}
		out = append(out, DemoCredential{Persona: p, KeyID: issued.Key.ID, Token: issued.Token})
	}
	return out, nil
}

// createPersonas creates the missing personas in one transaction, each
// announced like any new account.
func (s *Service) createPersonas(ctx context.Context) error {
	return identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if err := tx.LockDemoAccounts(ctx); err != nil {
			return fmt.Errorf("lock demo accounts: %w", err)
		}
		have, err := tx.DemoAccountIDs(ctx)
		if err != nil {
			return fmt.Errorf("list demo accounts: %w", err)
		}
		for _, p := range DemoPersonas {
			if slices.Contains(have, p.ID) {
				continue
			}
			handle := make([]byte, 32)
			if _, err := io.ReadFull(s.kernel.Random(), handle); err != nil {
				return fmt.Errorf("random user handle: %w", err)
			}
			u := identity.User{ID: p.ID, Kind: identity.KindPerson, Email: p.Email, DisplayName: p.DisplayName, Role: p.Role, Handle: handle, CreatedAt: s.kernel.Now()}
			if err := accounts.Insert(ctx, tx, u); err != nil {
				return err
			}
			if err := tx.AddDemoAccount(ctx, p.ID, identity.DemoPersona, s.kernel.Now()); err != nil {
				return fmt.Errorf("mark persona: %w", err)
			}
		}
		return nil
	})
}
