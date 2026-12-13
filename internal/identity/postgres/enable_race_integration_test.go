// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
	"github.com/data-insights-ai/aiyori/internal/identity/records"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
)

// An admin's enabling and a provider's change of the same account lock
// the account's row before its managed one, in that order both: while a
// change holds the account (as identity.WaysIn locks it), the enabling
// waits, and the change then updates the managed row and commits. In the
// opposite order the enabling would hold the managed row while it waits,
// and the change's update of it would deadlock.
func TestAnAdminsEnablingAndAProvidersChangeTakeTheAccountFirst(t *testing.T) {
	pool, store, service, _, asAda := oneAdmin(t)
	ctx := context.Background()
	gus, _, err := records.New(service, store).ImportPerson(ctx, uuid.New(), "gus@example.org", "Gus", false)
	if err != nil {
		t.Fatal(err)
	}
	provider := signon.SignOnProvider{
		ID: uuid.New(), Name: "ID", Kind: signon.KindOIDC, Issuer: "https://id.example.org", ClientID: "aiyori",
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := store.InsertSignOnProvider(ctx, provider); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Pool().Exec(ctx, "UPDATE identity.users SET disabled_at = now() WHERE id = $1", gus); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Pool().Exec(ctx, `INSERT INTO identity.managed_accounts (user_id, provider_id, external_id, disabled_by_provider, created_at, updated_at)
		VALUES ($1, $2, 'gus', true, now(), now())`, gus, provider.ID); err != nil {
		t.Fatal(err)
	}
	change := hold(t, pool)
	if _, err := change.Exec(ctx, "SELECT id FROM identity.users WHERE id = $1 FOR NO KEY UPDATE", gus); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := accounts.New(service, store).EnableUser(racing(t, asAda), gus)
		done <- err
	}()
	testdb.AwaitLockWait(t, pool, 1)
	if _, err := change.Exec(ctx, "UPDATE identity.managed_accounts SET updated_at = now() WHERE user_id = $1", gus); err != nil {
		t.Fatalf("the provider's change behind the enabling: %v", err)
	}
	if err := change.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("the enabling after the change: %v", err)
		}
	case <-time.After(raceLimit):
		t.Fatal("the enabling did not finish")
	}
}
