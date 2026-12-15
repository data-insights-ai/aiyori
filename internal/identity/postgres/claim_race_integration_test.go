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

// A sign-on claiming an imported account and an invitation adding a
// passkey to it take the same account lock: while a claim holds it (here
// a transaction that locked the account as identity.WaysIn does and links
// it), the registration waits, and runs once the claim committed. Without
// the lock in FinishRegistration it would not wait, and AwaitLockWait
// fails.
func TestARegistrationWaitsForAClaimOfTheAccount(t *testing.T) {
	pool, store, service, _, asAda := oneAdmin(t)
	ctx := context.Background()
	frank, _, err := records.New(service, store).ImportPerson(ctx, uuid.New(), "frank@example.org", "Frank", false)
	if err != nil {
		t.Fatal(err)
	}
	// As if Frank had redeemed a mailed link: an admin recovers only a
	// confirmed address.
	if err := store.ConfirmEmail(ctx, frank, "frank@example.org", time.Now()); err != nil {
		t.Fatal(err)
	}
	mail := identitytest.NewMailbox()
	mail.SendWith(invitations.New(service, store).SendMails) // the job that mails the link
	service.SetAccountMail(mail)
	if _, err := invitations.New(service, store).Invite(asAda, "frank@example.org", identity.RoleMember); err != nil {
		t.Fatal(err)
	}
	signUps := accounts.New(service, store)
	start, err := signUps.BeginRegistration(ctx, mustFragment(t, mail.RecoveryLink(frank)), "Frank", "Laptop")
	if err != nil || !start.Existing {
		t.Fatalf("start %+v, %v", start, err)
	}
	provider := signon.SignOnProvider{
		ID: uuid.New(), Name: "ID", Kind: signon.KindOIDC, Issuer: "https://id.example.org", ClientID: "aiyori",
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := store.InsertSignOnProvider(ctx, provider); err != nil {
		t.Fatal(err)
	}
	claim := hold(t, pool)
	if _, err := claim.Exec(ctx, "SELECT id FROM identity.users WHERE id = $1 FOR NO KEY UPDATE", frank); err != nil {
		t.Fatal(err)
	}
	if _, err := claim.Exec(ctx, `INSERT INTO identity.sign_on_links (id, user_id, provider_id, subject, created_at) VALUES ($1, $2, $3, 'frank', now())`,
		uuid.New(), frank, provider.ID); err != nil {
		t.Fatal(err)
	}
	answer := identitytest.Answer{Challenge: identitytest.Challenge(start.Options), CredentialID: []byte("frank's"), Handle: identitytest.Handle(start.Options)}
	race := racing(t, ctx)
	done := make(chan error, 1)
	go func() {
		_, err := signUps.FinishRegistration(race, start.CeremonyID, answer.Encode(), "Firefox")
		done <- err
	}()
	testdb.AwaitLockWait(t, pool, 1)
	if err := claim.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("the registration after the claim: %v", err)
		}
	case <-time.After(raceLimit):
		t.Fatal("the registration did not finish")
	}
	links, _ := store.SignOnLinksOfUser(ctx, frank)
	passkeys, _ := store.PasskeysOfUser(ctx, frank)
	if len(links) != 1 || len(passkeys) != 1 {
		t.Fatalf("links %+v, passkeys %+v", links, passkeys)
	}
}

// A sign-on finds an account by its address before it locks it: a
// promotion that commits in between is seen, as the account is read again
// under the lock. Without the re-read the claim takes an admin's account
// and the recovery links one whose role is no longer the invitation's.
func TestAPromotionBeforeTheLockStopsAClaimAndARecovery(t *testing.T) {
	f := newSignOnFixture(t, time.Now())
	ctx := context.Background()
	imports := records.New(f.service, f.store)
	carol, _, err := imports.ImportPerson(ctx, uuid.New(), "carol@example.org", "Carol", false)
	if err != nil {
		t.Fatal(err)
	}
	dave, _, err := imports.ImportPerson(ctx, uuid.New(), "dave@example.org", "Dave", false)
	if err != nil {
		t.Fatal(err)
	}
	// As if Dave had redeemed a mailed link: an admin recovers only a
	// confirmed address.
	if err := f.store.ConfirmEmail(ctx, dave, "dave@example.org", time.Now()); err != nil {
		t.Fatal(err)
	}
	mail := identitytest.NewMailbox()
	f.service.SetAccountMail(mail)
	mail.SendWith(invitations.New(f.service, f.store).SendMails) // the job that mails the link
	if _, err := invitations.New(f.service, f.store).Invite(f.asAda, "dave@example.org", identity.RoleMember); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		user  uuid.UUID
		start signon.SignOnStart
		want  error
	}{
		{carol, signon.SignOnStart{}, identity.ErrSignOnUnknown},
		{dave, signon.SignOnStart{InviteToken: mustFragment(t, mail.RecoveryLink(dave))}, identity.ErrInviteInvalid},
	} {
		f.flow.Person.Subject, f.flow.Person.Email = "sub-"+c.user.String(), map[uuid.UUID]string{carol: "carol@example.org", dave: "dave@example.org"}[c.user]
		promotion := hold(t, f.pool)
		if _, err := promotion.Exec(ctx, "UPDATE identity.users SET role = 'admin' WHERE id = $1", c.user); err != nil {
			t.Fatal(err)
		}
		race := racing(t, ctx)
		if _, err := f.signOns.StartSignOn(race, nil, f.provider.ID, c.start); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			_, err := f.signOns.FinishSignOn(race, nil, "Firefox")
			done <- err
		}()
		testdb.AwaitLockWait(t, f.pool, 1)
		if err := promotion.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		if err := <-done; !errors.Is(err, c.want) {
			t.Errorf("%s promoted before the lock: %v, want %v", f.flow.Person.Email, err, c.want)
		}
	}
}
