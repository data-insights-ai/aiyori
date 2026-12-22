// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/identity/keys"
)

// A key and an invitation wait for a demotion of the account they come
// from, see it and are refused. Stored without the account's lock they
// would miss the demotion's revocation; AwaitLockWait would fail.
func TestAKeyAndAnInvitationWaitForADemotionAndAreRefused(t *testing.T) {
	for name, c := range map[string]struct {
		create func(context.Context, *identity.Service, identity.Store) error
		want   error
	}{
		"a key with an admin scope": {func(ctx context.Context, s *identity.Service, store identity.Store) error {
			own, ok := store.(keys.Store)
			if !ok {
				return errors.New("no store of keys")
			}
			_, err := keys.New(s, own).CreateMyAPIKey(ctx, identity.NewAPIKey{Name: "CI", Scopes: []string{identity.ScopeIdentityAdminRead}})
			return err
		}, identity.ErrInvalidInput},
		"an invitation": {func(ctx context.Context, s *identity.Service, store identity.Store) error {
			own, ok := store.(invitations.Store)
			if !ok {
				return errors.New("no store of invitations")
			}
			_, err := invitations.New(s, own).Invite(ctx, "carol@example.org", identity.RoleMember)
			return err
		}, identity.ErrForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			pool, store, service, ada, asAda := oneAdmin(t)
			ctx := context.Background()
			demotion := hold(t, pool)
			if _, err := demotion.Exec(ctx, "UPDATE identity.users SET role = 'member' WHERE id = $1", ada.User.ID); err != nil {
				t.Fatal(err)
			}
			race := racing(t, asAda)
			done := make(chan error, 1)
			go func() { done <- c.create(race, service, store) }()
			testdb.AwaitLockWait(t, pool, 1)
			if err := demotion.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			if err := <-done; !errors.Is(err, c.want) {
				t.Errorf("after the demotion: %v, want %v", err, c.want)
			}
			live, err := store.APIKeysOfUser(ctx, ada.User.ID, time.Now())
			if err != nil || len(live) != 0 {
				t.Errorf("live keys %+v, %v; want none", live, err)
			}
		})
	}
}
