// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/identity/records"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
)

// An admin's enabling and a provider's change of the same account lock
// the account's row before its managed one, in that order both: while a
// change holds the account (as waysin.Of locks it), the enabling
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

// A sign-in waits for a disabling of its account, sees it and starts no
// session. Read without the account's lock, the session would be stored
// after the disabling ended the others, and work once the account is
// enabled; AwaitLockWait would fail.
func TestASignInWaitsForADisablingAndStartsNoSession(t *testing.T) {
	pool, store, service, _, _ := oneAdmin(t)
	ctx := context.Background()
	invite, err := invitations.New(service, store).Bootstrap(ctx, "bob@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	signIns := accounts.New(service, store)
	bob, key := register(t, signIns, invite.Link, "Bob")
	start, err := signIns.BeginLogin(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	answer := identitytest.Answer{Challenge: identitytest.Challenge(start.Options), CredentialID: key, Handle: bob.User.Handle}
	disabling := hold(t, pool)
	if _, err := disabling.Exec(ctx, "UPDATE identity.users SET disabled_at = now() WHERE id = $1", bob.User.ID); err != nil {
		t.Fatal(err)
	}
	race := racing(t, ctx)
	done := make(chan error, 1)
	go func() {
		_, err := signIns.FinishLogin(race, start.CeremonyID, answer.Encode(), "Safari")
		done <- err
	}()
	testdb.AwaitLockWait(t, pool, 1)
	if _, err := disabling.Exec(ctx, "UPDATE identity.sessions SET revoked_at = now() WHERE user_id = $1", bob.User.ID); err != nil {
		t.Fatalf("the disabling behind the sign-in: %v", err)
	}
	if err := disabling.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, identity.ErrCeremonyFailed) {
		t.Fatalf("the sign-in after the disabling: %v, want ErrCeremonyFailed", err)
	}
	live, err := store.SessionsOfUser(ctx, bob.User.ID, time.Now(), time.Time{})
	if err != nil || len(live) != 0 {
		t.Errorf("live sessions %v (%v), want none", live, err)
	}
}
