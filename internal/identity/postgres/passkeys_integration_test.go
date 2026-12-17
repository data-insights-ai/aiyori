// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"sync"
	"testing"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/identity/passkeys"
	"github.com/data-insights-ai/aiyori/internal/identity/postgres"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/identity/waysin"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// oneAdmin is Ada, registered with one passkey, on the real schema.
func oneAdmin(t *testing.T) (*pgxbackend.Pool, *postgres.Store, *identity.Service, identity.SignedIn, context.Context) {
	t.Helper()
	pool, _ := testdb.New(t)
	store := postgres.NewStore(pool, postgres.WithOutbox(outbox.NewWriter(outbox.Table(pool), func() {})))
	service, err := identity.NewService(store, identitytest.NewCeremonies(), &identitytest.Authenticator{},
		settingsWith(identity.ScopeIdentityRead, identity.ScopeIdentityAdminRead, identity.ScopeIdentityAdminWrite))
	if err != nil {
		t.Fatal(err)
	}
	invite, err := invitations.New(service, store).Bootstrap(context.Background(), "ada@example.org", identity.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	ada, _ := register(t, accounts.New(service, store), invite.Link, "Ada")
	return pool, store, service, ada, principal(t, service, ada.Token)
}

// Removing a passkey against the real schema, as the app login: the
// session remembers its passkey, the removal ends that session in the
// same transaction and deletes the row, and the last passkey stays.
func TestRemovingAPasskeyAgainstPostgreSQL(t *testing.T) {
	_, store, service, ada, asAda := oneAdmin(t)
	ctx := context.Background()
	part := passkeys.New(service, store)
	mine, err := part.Mine(asAda)
	if err != nil || len(mine) != 1 {
		t.Fatalf("passkeys %v, %v", mine, err)
	}
	if err := part.RemoveMine(asAda, mine[0].ID); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("removing the last passkey: %v", err)
	}
	spare := identity.Passkey{
		ID: uuid.New(), UserID: ada.User.ID, Credential: identity.Credential{ID: []byte("spare"), Data: []byte("{}")},
		Name: "Spare", CreatedAt: time.Now(),
	}
	if err := store.InsertPasskey(ctx, spare); err != nil {
		t.Fatal(err)
	}
	if err := part.RemoveMine(asAda, mine[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Authenticate(ctx, ada.Token); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("the removed passkey's session: %v", err)
	}
	left, err := store.PasskeysOfUser(ctx, ada.User.ID)
	if err != nil || len(left) != 1 || left[0].ID != spare.ID {
		t.Errorf("left %v, %v; want the spare", left, err)
	}
	if err := store.DeletePasskey(ctx, spare.ID, uuid.New()); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("deleting another account's passkey: %v", err)
	}
}

// Removing the last passkey and unlinking the last link at once: with the
// account held, both removals queue on its lock (waysin.Of); once it
// is released one goes and the other is refused, and the account keeps a
// way in. Without the lock neither would wait, and AwaitLockWait fails.
func TestConcurrentRemovalsKeepTheLastWayIn(t *testing.T) {
	pool, store, service, ada, asAda := oneAdmin(t)
	ctx := context.Background()
	provider := exampleProvider()
	if err := store.InsertSignOnProvider(ctx, provider); err != nil {
		t.Fatal(err)
	}
	link := identity.SignOnLink{ID: uuid.New(), UserID: ada.User.ID, ProviderID: provider.ID, Issuer: provider.Issuer, Subject: "ada", CreatedAt: time.Now()}
	if err := store.InsertSignOnLink(ctx, link); err != nil {
		t.Fatal(err)
	}
	mine, err := passkeys.New(service, store).Mine(asAda)
	if err != nil || len(mine) != 1 {
		t.Fatalf("passkeys %v, %v", mine, err)
	}

	held := hold(t, pool)
	race := racing(t, asAda)
	if _, err := held.Exec(ctx, "SELECT id FROM identity.users WHERE id = $1 FOR NO KEY UPDATE", ada.User.ID); err != nil {
		t.Fatal(err)
	}
	var done sync.WaitGroup
	errs := make([]error, 2)
	done.Go(func() { errs[0] = passkeys.New(service, store).RemoveMine(race, mine[0].ID) })
	done.Go(func() { errs[1] = signon.New(service, store).Unlink(race, link.ID) })
	testdb.AwaitLockWait(t, pool, 2)
	if err := held.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	done.Wait()

	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("both or neither removal went through: %v", errs)
	}
	if !errors.Is(errs[0], identity.ErrConflict) && !errors.Is(errs[1], identity.ErrConflict) {
		t.Errorf("the refused removal: %v, want a conflict", errs)
	}
	left, _ := store.PasskeysOfUser(ctx, ada.User.ID)
	links, _ := store.SignOnLinksOfUser(ctx, ada.User.ID)
	if len(left)+len(links) != 1 {
		t.Errorf("%d passkeys and %d links left, want one way in", len(left), len(links))
	}
}

// Removing the emergency account's last passkey while "SSO only" is
// turned on: both lock the passkeys, then the admins, before they decide,
// so with the admins held both queue, one goes after the other and sees
// its outcome, and the workspace never ends in SSO only without an
// emergency account with a passkey.
func TestRemovingAnEmergencyPasskeyWhileSSOOnlyIsTurnedOn(t *testing.T) {
	pool, store, service, ada, asAda := oneAdmin(t)
	ctx := context.Background()
	provider := exampleProvider()
	if err := store.InsertSignOnProvider(ctx, provider); err != nil {
		t.Fatal(err)
	}
	link := identity.SignOnLink{ID: uuid.New(), UserID: ada.User.ID, ProviderID: provider.ID, Issuer: provider.Issuer, Subject: "ada", CreatedAt: time.Now()}
	if err := store.InsertSignOnLink(ctx, link); err != nil {
		t.Fatal(err)
	}
	mine, err := passkeys.New(service, store).Mine(asAda)
	if err != nil || len(mine) != 1 {
		t.Fatalf("passkeys %v, %v", mine, err)
	}
	if err := store.SetEmergencyAccounts(ctx, []uuid.UUID{ada.User.ID}, time.Now()); err != nil {
		t.Fatal(err)
	}

	held := hold(t, pool)
	race := racing(t, asAda)
	if _, err := held.Exec(ctx, "SELECT id FROM identity.users WHERE role = 'admin' FOR UPDATE"); err != nil {
		t.Fatal(err)
	}
	var done sync.WaitGroup
	errs := make([]error, 2)
	done.Go(func() { errs[0] = passkeys.New(service, store).RemoveMine(race, mine[0].ID) })
	done.Go(func() {
		_, errs[1] = signon.New(service, store).UpdateSignOnRules(race, identity.SignOnRules{SSOOnly: true})
	})
	testdb.AwaitLockWait(t, pool, 2)
	if err := held.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	done.Wait()

	if (errs[0] == nil) == (errs[1] == nil) || (!errors.Is(errs[0], waysin.ErrNoEmergencyAccess) && !errors.Is(errs[1], waysin.ErrNoEmergencyAccess)) {
		t.Fatalf("want one through and the other refused for the emergency passkey: %v", errs)
	}
	rules, err := store.SignOnRules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	left, _ := store.PasskeysOfUser(ctx, ada.User.ID)
	if rules.SSOOnly && len(left) == 0 {
		t.Error("SSO only without an emergency passkey")
	}
}

// A sign-in with the passkey still running while an admin's passkey is
// removed: the sign-in has updated the passkey's row and then starts a
// session, which needs the account. The removal waits on the passkey
// before it locks the admins, so the session goes in, the sign-in
// commits, and the removal then ends that session too; locking the
// admins first would deadlock the two.
func TestRemovingAPasskeyWhileItSignsIn(t *testing.T) {
	pool, store, service, ada, asAda := oneAdmin(t)
	ctx := context.Background()
	provider := exampleProvider()
	if err := store.InsertSignOnProvider(ctx, provider); err != nil {
		t.Fatal(err)
	}
	link := identity.SignOnLink{ID: uuid.New(), UserID: ada.User.ID, ProviderID: provider.ID, Issuer: provider.Issuer, Subject: "ada", CreatedAt: time.Now()}
	if err := store.InsertSignOnLink(ctx, link); err != nil {
		t.Fatal(err)
	}
	mine, err := passkeys.New(service, store).Mine(asAda)
	if err != nil || len(mine) != 1 {
		t.Fatalf("passkeys %v, %v", mine, err)
	}

	// The sign-in's first step, as accounts.FinishLogin takes it.
	signIn := hold(t, pool)
	race := racing(t, asAda)
	if _, err := signIn.Exec(ctx, "UPDATE identity.passkeys SET last_used_at = now() WHERE id = $1", mine[0].ID); err != nil {
		t.Fatal(err)
	}
	var done sync.WaitGroup
	var removed error
	done.Go(func() { removed = passkeys.New(service, store).RemoveMine(race, mine[0].ID) })
	testdb.AwaitLockWait(t, pool, 1)
	// Its second step: the session, which takes KEY SHARE on the account.
	session := uuid.New()
	token := sha256.Sum256(session[:])
	if _, err := signIn.Exec(ctx, `INSERT INTO identity.sessions (id, token_hash, user_id, user_agent, created_at, last_seen_at, expires_at, passkey_id)
		VALUES ($1, $2, $3, 'phone', now(), now(), now() + interval '1 day', $4)`, session, token[:], ada.User.ID, mine[0].ID); err != nil {
		t.Fatalf("the sign-in's session while the removal waits: %v", err)
	}
	if err := signIn.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	done.Wait()
	if removed != nil {
		t.Fatalf("the removal after the sign-in: %v", removed)
	}
	if s, err := store.SessionByID(ctx, session); err != nil || !s.Revoked {
		t.Errorf("the sign-in's session: %+v, %v; want it ended with its passkey", s, err)
	}
}

// raceLimit bounds each racing call of these tests, so a lock that never
// frees fails the call with its error instead of hanging the run; no busy
// machine reaches it otherwise.
const raceLimit = time.Minute

// hold begins a transaction that the test's cleanup rolls back whatever
// happens, so the calls queued behind it always get their turn.
func hold(t *testing.T, pool *pgxbackend.Pool) pgx.Tx {
	t.Helper()
	tx, err := pool.Pool().Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	return tx
}

// racing is ctx with raceLimit, canceled at the test's end.
func racing(t *testing.T, ctx context.Context) context.Context {
	ctx, cancel := context.WithTimeout(ctx, raceLimit)
	t.Cleanup(cancel)
	return ctx
}

// exampleProvider is a generic OpenID Connect provider as an admin adds
// one (signon.KindOIDC; the column takes no provider without a kind).
func exampleProvider() signon.SignOnProvider {
	return signon.SignOnProvider{ID: uuid.New(), Kind: signon.KindOIDC, Name: "Example", Issuer: "https://id.example.org", ClientID: "aiyori",
		CreatedAt: time.Now(), UpdatedAt: time.Now()}
}
