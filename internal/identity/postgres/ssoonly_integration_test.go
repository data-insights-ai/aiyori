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

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/identity/postgres"
	"github.com/data-insights-ai/aiyori/internal/identity/records"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
)

// memberUnderRace is Ada, the emergency account, and Erin, a member with
// one passkey, on the real schema.
func memberUnderRace(t *testing.T) (ssoOnlyRace, identity.SignedIn, []byte) {
	return underRace(t, "erin@example.org", identity.RoleMember)
}

// underRace is Ada, the emergency account, and someone of role with one
// passkey, on the real schema.
func underRace(t *testing.T, email string, role identity.Role) (ssoOnlyRace, identity.SignedIn, []byte) {
	t.Helper()
	pool, store, service, ada, asAda := oneAdmin(t)
	if err := store.SetEmergencyAccounts(t.Context(), []uuid.UUID{ada.User.ID}, time.Now()); err != nil {
		t.Fatal(err)
	}
	invite, err := invitations.New(service, store).Bootstrap(context.Background(), email, role)
	if err != nil {
		t.Fatal(err)
	}
	r := ssoOnlyRace{pool: pool, store: store, service: service, accounts: accounts.New(service, store), asAda: asAda}
	person, credential := register(t, r.accounts, invite.Link, email)
	return r, person, credential
}

type ssoOnlyRace struct {
	pool     *pgxbackend.Pool
	store    *postgres.Store
	service  *identity.Service
	accounts *accounts.Service
	asAda    context.Context
}

func (r ssoOnlyRace) turnOn(ctx context.Context) error {
	_, err := signon.New(r.service, r.store).UpdateSignOnRules(ctx, identity.SignOnRules{SSOOnly: true})
	return err
}

// A member's passkey sign-in that has updated its passkey's row when "SSO
// only" is turned on: turning it on waits on the passkey, the sign-in's
// session goes in and commits, and turning it on then ends that session
// and deletes the passkey.
func TestASignInThatCameFirstEndsWithSSOOnly(t *testing.T) {
	r, erin, _ := memberUnderRace(t)
	ctx := context.Background()
	mine, err := r.store.PasskeysOfUser(ctx, erin.User.ID)
	if err != nil || len(mine) != 1 {
		t.Fatalf("passkeys %v, %v", mine, err)
	}
	signIn := hold(t, r.pool)
	if _, err := signIn.Exec(ctx, "UPDATE identity.passkeys SET last_used_at = now() WHERE id = $1", mine[0].ID); err != nil {
		t.Fatal(err)
	}
	var done sync.WaitGroup
	var turned error
	done.Go(func() { turned = r.turnOn(racing(t, r.asAda)) })
	testdb.AwaitLockWait(t, r.pool, 1)
	session := uuid.New()
	token := sha256.Sum256(session[:])
	if _, err := signIn.Exec(ctx, `INSERT INTO identity.sessions (id, token_hash, user_id, user_agent, created_at, last_seen_at, expires_at, passkey_id)
		VALUES ($1, $2, $3, 'phone', now(), now(), now() + interval '1 day', $4)`, session, token[:], erin.User.ID, mine[0].ID); err != nil {
		t.Fatalf("the sign-in's session while SSO only waits: %v", err)
	}
	if err := signIn.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	done.Wait()
	if turned != nil {
		t.Fatalf("turning SSO only on after the sign-in: %v", turned)
	}
	if s, err := r.store.SessionByID(ctx, session); err != nil || !s.Revoked {
		t.Errorf("the sign-in's session: %+v, %v; want it ended", s, err)
	}
	if left, _ := r.store.PasskeysOfUser(ctx, erin.User.ID); len(left) != 0 {
		t.Errorf("the member kept %d passkeys", len(left))
	}
}

// A member's passkey sign-in that starts while "SSO only" is being turned
// on: turning it on holds the passkeys and waits on the admins, the
// sign-in waits on its passkey, and once turning it on commits the
// sign-in finds the passkey gone and is refused, with no session.
func TestASignInRacingSSOOnlyIsRefused(t *testing.T) {
	r, erin, credential := memberUnderRace(t)
	ctx := context.Background()
	admins := hold(t, r.pool)
	if _, err := admins.Exec(ctx, "SELECT id FROM identity.users WHERE role = 'admin' FOR UPDATE"); err != nil {
		t.Fatal(err)
	}
	var done sync.WaitGroup
	var turned, signedIn error
	done.Go(func() { turned = r.turnOn(racing(t, r.asAda)) })
	testdb.AwaitLockWait(t, r.pool, 1)
	start, err := r.accounts.BeginLogin(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	answer := identitytest.Answer{Challenge: identitytest.Challenge(start.Options), CredentialID: credential, Handle: erin.User.Handle}
	done.Go(func() {
		_, signedIn = r.accounts.FinishLogin(racing(t, ctx), start.CeremonyID, answer.Encode(), "phone")
	})
	testdb.AwaitLockWait(t, r.pool, 2)
	if err := admins.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	done.Wait()
	if turned != nil {
		t.Fatalf("turning SSO only on: %v", turned)
	}
	if !errors.Is(signedIn, identity.ErrCeremonyFailed) {
		t.Errorf("the racing sign-in: %v, want it refused", signedIn)
	}
	if sessions, _ := r.store.SessionsOfUser(ctx, erin.User.ID, time.Now(), time.Time{}); len(sessions) != 0 {
		t.Errorf("the member has %d live sessions", len(sessions))
	}
}

// A registration that finishes while "SSO only" is turned on: it holds
// the rules first, so with the admins held, turning it on holds the rules
// and the passkeys and waits on the admins, the registration waits on the
// rules, and once turning it on commits the registration reads them anew
// and is refused. Without that hold the registration would insert a
// passkey that turning it on never saw, and it would outlive the switch.
func TestARegistrationRacingSSOOnlyIsRefused(t *testing.T) {
	r, _, _ := memberUnderRace(t)
	ctx := context.Background()
	invite, err := invitations.New(r.service, r.store).Bootstrap(ctx, "hans@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	start, err := r.accounts.BeginRegistration(ctx, mustFragment(t, invite.Link), "Hans", "Laptop")
	if err != nil {
		t.Fatal(err)
	}
	admins := hold(t, r.pool)
	if _, err := admins.Exec(ctx, "SELECT id FROM identity.users WHERE role = 'admin' FOR UPDATE"); err != nil {
		t.Fatal(err)
	}
	var done sync.WaitGroup
	var turned, registered error
	done.Go(func() { turned = r.turnOn(racing(t, r.asAda)) })
	testdb.AwaitLockWait(t, r.pool, 1)
	answer := identitytest.Answer{Challenge: identitytest.Challenge(start.Options), CredentialID: []byte("hans"), Handle: identitytest.Handle(start.Options)}
	done.Go(func() {
		_, registered = r.accounts.FinishRegistration(racing(t, ctx), start.CeremonyID, answer.Encode(), "Firefox")
	})
	testdb.AwaitLockWait(t, r.pool, 2)
	if err := admins.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	done.Wait()
	if turned != nil {
		t.Fatalf("turning SSO only on: %v", turned)
	}
	if !errors.Is(registered, identity.ErrForbidden) {
		t.Errorf("the racing registration: %v, want it refused", registered)
	}
	if _, err := r.store.UserByEmail(ctx, "hans@example.org"); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("the refused registration left an account: %v", err)
	}
}

// Erasing an admin while "SSO only" is turned on: both lock the passkeys
// before the admins. With the admins held, the erasure starts first and
// holds the admin's passkeys, waiting on the admins; turning it on then
// waits on those passkeys. Once the admins are free the erasure goes
// through and turning it on after it. Were the admins locked before the
// passkeys, turning it on would hold every passkey and wait on the admins
// while the erasure, holding the admins, waited on the passkeys it
// deletes: a deadlock.
func TestErasingAnAdminWhileSSOOnlyIsTurnedOn(t *testing.T) {
	r, grace, _ := underRace(t, "grace@example.org", identity.RoleAdmin)
	ctx := context.Background()
	admins := hold(t, r.pool)
	if _, err := admins.Exec(ctx, "SELECT id FROM identity.users WHERE role = 'admin' FOR UPDATE"); err != nil {
		t.Fatal(err)
	}
	var done sync.WaitGroup
	var turned, erased error
	done.Go(func() { erased = records.New(r.service, r.store).EraseAccount(racing(t, r.asAda), grace.User.ID) })
	testdb.AwaitLockWait(t, r.pool, 1)
	done.Go(func() { turned = r.turnOn(racing(t, r.asAda)) })
	testdb.AwaitLockWait(t, r.pool, 2)
	if err := admins.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	done.Wait()
	if turned != nil || erased != nil {
		t.Fatalf("turning SSO only on: %v; erasing the admin: %v", turned, erased)
	}
	if left, _ := r.store.PasskeysOfUser(ctx, grace.User.ID); len(left) != 0 {
		t.Errorf("the erased admin kept %d passkeys", len(left))
	}
}
