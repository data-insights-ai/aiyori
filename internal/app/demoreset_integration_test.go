// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package app

import (
	"bytes"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/cores"
	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	identityhttp "github.com/data-insights-ai/aiyori/internal/identity/httpapi"
	identitypostgres "github.com/data-insights-ai/aiyori/internal/identity/postgres"
	"github.com/data-insights-ai/aiyori/internal/identity/records"
	"github.com/data-insights-ai/aiyori/internal/identity/visitors"
)

func demoIdentities(t *testing.T) func(identity.Store) *identity.Service {
	t.Helper()
	scopes, err := identityhttp.LoadScopes()
	if err != nil {
		t.Fatal(err)
	}
	idSettings := identity.Settings{PublicURL: &url.URL{Scheme: "https", Host: "demo.example"}, Scopes: scopes.Names(), Limits: cores.UploadLimits}
	return func(store identity.Store) *identity.Service {
		service, err := identity.NewService(store, nil, nil, idSettings, identity.WithDemo(identity.DemoSettings{Language: "en", MaxVisitors: 10}))
		if err != nil {
			t.Fatal(err)
		}
		return service
	}
}

// The reset, as the schema owner, empties a demo database to what the
// migrations left, files included, and mints the personas' keys again; a
// database with accounts but no demo account it refuses.
func TestTheDemoResetRestoresAFreshDatabase(t *testing.T) {
	pool, name := testdb.New(t)
	ctx := t.Context()
	owner := testdb.Pool(t, name, "aiyori_migrate")
	identities := demoIdentities(t)
	ownerStore := identitypostgres.NewStore(owner, identitypostgres.WithOutbox(notifyingOutbox(owner).cores))
	minted := visitors.New(identities(ownerStore), ownerStore)
	if _, err := minted.MintDemoPersonaKeys(ctx, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Pool().Exec(ctx, `UPDATE identity.workspace SET name = 'Visitor was here'`); err != nil {
		t.Fatal(err)
	}
	files := t.TempDir()
	if err := os.WriteFile(filepath.Join(files, "upload"), []byte("visitor's file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := resetDemo(ctx, owner, files, identities); err != nil {
		t.Fatal(err)
	}
	var users, demo int
	var workspace string
	const counts = `SELECT (SELECT count(*) FROM identity.users), (SELECT count(*) FROM identity.demo_accounts),
		(SELECT name FROM identity.workspace)`
	err := pool.Pool().QueryRow(ctx, counts).Scan(&users, &demo, &workspace)
	if err != nil {
		t.Fatal(err)
	}
	if users != 0 || demo != 0 || workspace != "Aiyori" {
		t.Errorf("after the reset: %d users, %d demo accounts, workspace %q", users, demo, workspace)
	}
	if left, _ := os.ReadDir(files); len(left) != 0 {
		t.Errorf("files left: %v", left)
	}
	creds, err := minted.MintDemoPersonaKeys(ctx, time.Now().Add(time.Hour))
	if err != nil || len(creds) != len(visitors.DemoPersonas) {
		t.Fatalf("persona keys after the reset: %d, %v", len(creds), err)
	}
	if err := deleteKeys(ctx, owner, creds); err != nil {
		t.Fatal(err)
	}

	if _, err := pool.Pool().Exec(ctx, `TRUNCATE identity.demo_accounts`); err == nil {
		t.Fatal("the app login may truncate")
	}
	real := identity.User{
		ID: uuid.New(), Kind: identity.KindPerson, Email: "someone@example.org", DisplayName: "Someone",
		Role: identity.RoleAdmin, Handle: bytes.Repeat([]byte{1}, 32), CreatedAt: time.Now(),
	}
	if err := identitypostgres.NewStore(pool).InsertUser(ctx, real); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Pool().Exec(ctx, `DELETE FROM identity.demo_accounts`); err != nil {
		t.Fatal(err)
	}
	if err := resetDemo(ctx, owner, files, identities); !errors.Is(err, identity.ErrNotADemo) {
		t.Errorf("reset of a database without demo accounts = %v, want ErrNotADemo", err)
	}
}

// The app login forgets an erased visitor through forget_demo_visitor,
// and nothing else: not a live visitor, not a persona.
func TestOnlyAnErasedVisitorIsForgotten(t *testing.T) {
	pool, _ := testdb.New(t)
	ctx := audit.WithRequest(t.Context(), audit.Request{IP: "203.0.113.7"})
	store := identitypostgres.NewStore(pool, identitypostgres.WithOutbox(notifyingOutbox(pool).cores))
	service := demoIdentities(t)(store)
	visit, err := visitors.New(service, store).StartDemoVisit(ctx, "Firefox")
	if err != nil {
		t.Fatal(err)
	}
	creds, err := visitors.New(service, store).MintDemoPersonaKeys(ctx, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{visit.User.ID, creds[1].Persona.ID} {
		if err := visitors.New(service, store).ForgetDemoVisitor(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := records.New(service, store).EraseAccount(ctx, visit.User.ID); err != nil {
		t.Fatal(err)
	}
	if err := records.New(service, store).EraseAccount(ctx, creds[1].Persona.ID); err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{visit.User.ID, creds[1].Persona.ID} {
		if err := visitors.New(service, store).ForgetDemoVisitor(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	var visitor, persona int
	if err := pool.Pool().QueryRow(ctx, `SELECT count(*) FILTER (WHERE id = $1), count(*) FILTER (WHERE id = $2) FROM identity.users`,
		visit.User.ID, creds[1].Persona.ID).Scan(&visitor, &persona); err != nil {
		t.Fatal(err)
	}
	if visitor != 0 || persona != 1 {
		t.Errorf("after forgetting: visitor %d, persona %d rows", visitor, persona)
	}
}
