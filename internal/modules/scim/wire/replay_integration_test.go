// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package wire_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
	"uuid"

	kitauditlog "github.com/bds421/rho-kit/observability/v2/auditlog"

	"github.com/data-insights-ai/aiyori/internal/app/cores"
	"github.com/data-insights-ai/aiyori/internal/app/features"
	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/scim"
	"github.com/data-insights-ai/aiyori/internal/modules/scim/scimtest"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// The recorded sequences of Okta and Entra create, change, deactivate
// and delete accounts and groups against PostgreSQL: identity's schema
// and the groups module's, through the endpoint as the connection's key.
// The test is external because it migrates a database with
// internal/app/testdb, which imports the module list and so this package.
func TestTheRecordedSCIMSequencesAgainstPostgreSQL(t *testing.T) {
	for _, name := range scimtest.Sequences {
		t.Run(name, func(t *testing.T) {
			scimtest.Replay(t, name, onPostgreSQL(t))
		})
	}
}

// onPostgreSQL is the endpoint on a database of its own, with a connected
// provider, answering as the connection's key.
func onPostgreSQL(t *testing.T) scimtest.Do {
	t.Helper()
	pool, _ := testdb.New(t)
	store := testdb.IdentityStore(pool, false)
	service, err := identity.NewService(store, identitytest.NewCeremonies(), &identitytest.Authenticator{}, identitytest.Settings())
	if err != nil {
		t.Fatal(err)
	}
	parts := cores.IdentityParts(service, store, cores.IdentityOptions{})
	ada := identity.User{ID: uuid.NewV7(), Kind: identity.KindPerson, Email: "ada@example.org", DisplayName: "Ada", Role: identity.RoleAdmin,
		Handle: bytes.Repeat([]byte{1}, 32), CreatedAt: time.Now()}
	if err := store.InsertUser(t.Context(), ada); err != nil {
		t.Fatal(err)
	}
	provider := signon.SignOnProvider{ID: uuid.New(), Kind: signon.KindOIDC, Name: "Okta", Issuer: "https://example.okta.com", ClientID: "aiyori",
		CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err := store.InsertSignOnProvider(t.Context(), provider); err != nil {
		t.Fatal(err)
	}
	session := identity.WithPrincipal(t.Context(), identity.Principal{UserID: ada.ID, Role: identity.RoleAdmin, SessionID: uuid.NewV7(), SignedInAt: time.Now()})
	c, err := parts.Provisioning.Connect(session, provider.ID)
	if err != nil {
		t.Fatal(err)
	}
	key, err := service.AuthenticateKey(t.Context(), c.Token)
	if err != nil {
		t.Fatal(err)
	}
	log := kitauditlog.New(kitauditlog.NewMemoryStore(),
		kitauditlog.WithChainKey(bytes.Repeat([]byte{1}, 32)), kitauditlog.WithCursorKey(bytes.Repeat([]byte{2}, 32)))
	audits, err := audit.NewService(log, audit.Settings{}, func(context.Context) error { return nil }, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	core := moduletest.Core(t)
	// A 500 hides its cause from the provider; the test shows it.
	core.Logger = slog.New(slog.NewTextHandler(t.Output(), nil))
	core.Pool, core.Events, core.Identity, core.IdentityParts, core.Audit = pool, outbox.NewWriter(outbox.Table(pool), nil), service, parts, audits
	built, err := module.BuildAll(module.WithNeeds(features.List(), scim.ModuleName), &module.Env{}, core)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(built, func(b module.Built) bool { return b.Name == scim.ModuleName })
	endpoint, err := built[i].Endpoint.Serve(module.Calls{})
	if err != nil {
		t.Fatal(err)
	}
	return func(method, path string, body []byte) (int, []byte) {
		req := httptest.NewRequestWithContext(identity.WithPrincipal(context.Background(), key), method, "/api/v1/scim/v2"+path, bytes.NewReader(body))
		rec := httptest.NewRecorder()
		endpoint.ServeHTTP(rec, req)
		out, _ := io.ReadAll(rec.Body)
		return rec.Code, out
	}
}
