// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"slices"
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
	"github.com/data-insights-ai/aiyori/internal/identity/signon/signontest"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// signOnFixture is the service on the real schema with a provider that
// Ada, an admin with a passkey, added, sign-up for example.org and SSO
// only; signOn signs the flow's person in.
type signOnFixture struct {
	pool     *pgxbackend.Pool
	service  *identity.Service
	store    *postgres.Store
	signOns  *signon.Service
	flow     *signontest.SignOnFlow
	ada      identity.SignedIn
	asAda    context.Context
	provider signon.SignOnProvider
}

func newSignOnFixture(t *testing.T, now time.Time) *signOnFixture {
	t.Helper()
	pool, _ := testdb.New(t)
	flow := &signontest.SignOnFlow{Person: signon.SignOnAnswer{Subject: "sub-1", Email: "carol@example.org", EmailVerified: true, Name: "Carol"}}
	store := postgres.NewStore(pool, postgres.WithOutbox(outbox.NewWriter(outbox.Table(pool), func() {})))
	service, err := identity.NewService(store, identitytest.NewCeremonies(), &identitytest.Authenticator{},
		settingsWith(identity.ScopeIdentityAdminRead, identity.ScopeIdentityAdminWrite),
		identity.WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}
	signOns := signon.New(service, store, signon.WithFlow(flow, signontest.Secrets{}))
	ctx := context.Background()
	if rules, err := store.SignOnRules(ctx); err != nil || rules.SSOOnly {
		t.Fatalf("the migration's rules: %+v, %v", rules, err)
	}
	invite, _ := invitations.New(service, store).Bootstrap(ctx, "ada@example.org", identity.RoleAdmin)
	ada, _ := register(t, accounts.New(service, store), invite.Link, "Ada")
	asAda := principal(t, service, ada.Token)
	provider := createProvider(t, signOns, store, asAda)
	return &signOnFixture{pool: pool, service: service, signOns: signOns, store: store, flow: flow, ada: ada, asAda: asAda, provider: provider}
}

func (f *signOnFixture) signOn() (signon.SignOnOutcome, error) {
	ctx := context.Background()
	if _, err := f.signOns.StartSignOn(ctx, nil, f.provider.ID, signon.SignOnStart{}); err != nil {
		return signon.SignOnOutcome{}, err
	}
	return f.signOns.FinishSignOn(ctx, nil, "Firefox")
}

// createProvider adds a provider with a secret, which is stored sealed, and
// sees the same issuer and client refused a second time.
func createProvider(t *testing.T, service *signon.Service, store *postgres.Store, asAda context.Context) signon.SignOnProvider {
	t.Helper()
	ctx := context.Background()
	provider, err := service.CreateSignOnProvider(asAda, signon.SignOnProviderChange{
		Name: new("Example"), Issuer: new("https://login.example.org"), ClientID: new("aiyori"), ClientSecret: new("s3cret"),
		SignUpDomains: &[]string{"example.org"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.CreateSignOnProvider(asAda, signon.SignOnProviderChange{
		Name: new("Twice"), Issuer: new("https://login.example.org"), ClientID: new("aiyori"),
	}); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("the same issuer and client twice: %v", err)
	}
	stored, err := store.SignOnProvider(ctx, provider.ID)
	if err != nil || string(stored.SealedSecret) == "s3cret" || !stored.HasSecret() {
		t.Fatalf("stored provider %+v, %v", stored, err)
	}
	tenant := "0b6f5c1e-3f0a-4a63-9a43-2f3c6d1b7e55"
	entra, err := service.CreateSignOnProvider(asAda, signon.SignOnProviderChange{
		Kind: new(signon.KindEntra), Name: new("Entra"), TenantID: &tenant, ClientID: new("aiyori"), SignUpDomains: &[]string{"example.net"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if stored, err := store.SignOnProvider(ctx, entra.ID); err != nil || stored.Kind != signon.KindEntra || stored.TenantID.String() != tenant ||
		stored.Issuer != signon.EntraIssuer(stored.TenantID) || !slices.Equal(stored.SignUpDomains, []string{"example.net"}) {
		t.Fatalf("stored Entra provider %+v, %v", stored, err)
	}
	if err := service.DeleteSignOnProvider(asAda, entra.ID); err != nil {
		t.Fatal(err)
	}
	return provider
}

// An imported account, which has no way in, is claimed by the first
// sign-on of its address against the real schema, and only by that one.
func TestAnImportedAccountIsClaimedOnce(t *testing.T) {
	f := newSignOnFixture(t, time.Now())
	id, _, err := records.New(f.service, f.store).ImportPerson(context.Background(), uuid.New(), "carol@example.org", "Carol", false)
	if err != nil {
		t.Fatal(err)
	}
	out, err := f.signOn()
	if err != nil || out.SignedIn.User.ID != id {
		t.Fatalf("the claim: %+v, %v", out, err)
	}
	f.flow.Person.Subject = "sub-2"
	if _, err := f.signOn(); !errors.Is(err, identity.ErrSignOnUnknown) {
		t.Fatalf("a second subject claimed it again: %v", err)
	}
}

// Unlinking while the provider is deleted: unlinking holds the account and
// shares the provider before it ends the link's sessions and deletes the
// link; deleting locks the provider first. With a session of the link
// held, the deletion starts first and holds the provider, waiting on the
// session; the unlinking then waits on the provider. Once the session is
// free the deletion goes through, and the unlinking finds its link gone.
// Were the provider locked last, the deletion would hold the sessions and
// wait on the provider while the unlinking, sharing it, waited on them.
func TestUnlinkingWhileTheProviderIsDeleted(t *testing.T) {
	f := newSignOnFixture(t, time.Now())
	ctx := context.Background()
	f.flow.Person.Subject, f.flow.Person.Email = "sub-ada", "ada@example.org"
	if _, err := f.signOns.StartSignOnLink(f.asAda, nil, f.provider.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.signOns.FinishSignOn(ctx, nil, "Firefox"); err != nil {
		t.Fatal(err)
	}
	signedIn, err := f.signOn()
	if err != nil || signedIn.SignedIn == nil {
		t.Fatalf("ada's sign-on: %+v, %v", signedIn, err)
	}
	links, err := f.store.SignOnLinksOfUser(ctx, f.ada.User.ID)
	if err != nil || len(links) != 1 {
		t.Fatalf("ada's links: %v, %v", links, err)
	}
	session := hold(t, f.pool)
	if _, err := session.Exec(ctx, "SELECT id FROM identity.sessions WHERE id = $1 FOR UPDATE", signedIn.SignedIn.SessionID); err != nil {
		t.Fatal(err)
	}
	var done sync.WaitGroup
	var deleted, unlinked error
	done.Go(func() { deleted = f.signOns.DeleteSignOnProvider(racing(t, f.asAda), f.provider.ID) })
	testdb.AwaitLockWait(t, f.pool, 1)
	done.Go(func() { unlinked = f.signOns.Unlink(racing(t, f.asAda), links[0].ID) })
	testdb.AwaitLockWait(t, f.pool, 2)
	if err := session.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	done.Wait()
	if deleted != nil {
		t.Fatalf("deleting the provider: %v", deleted)
	}
	if unlinked != nil && !errors.Is(unlinked, identity.ErrNotFound) {
		t.Errorf("the unlinking: %v, want it through or its link gone", unlinked)
	}
}
