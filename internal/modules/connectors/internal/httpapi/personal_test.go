// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"context"
	"net/url"
	"slices"
	"testing"
	"uuid"

	"github.com/bds421/rho-kit/auth/oauth2/v2"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/connectorstest"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/internal/httpapi"
)

// A person's export holds their own connectors and connections by the
// server they name, never a token; their erasure removes both, and each
// removed connector is told, so the skills it imported go with it.
func TestThePersonalPartExportsAndErasesAPersonsConnectors(t *testing.T) {
	store := connectorstest.NewConnectors()
	service := connectors.NewService(connectors.Ports{
		Store: store, Sealer: connectorstest.Sealer{}, Remote: &connectorstest.Remote{}, States: oauth2.NewMemoryStateStore(),
		Scopes: connectorstest.Scopes{}, Admins: admins{}, Audit: &audittest.Recorder{}, PublicURL: &url.URL{Scheme: "https", Host: "chat.example"},
	})
	admin := identity.WithPrincipal(context.Background(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin})
	person := uuid.NewV7()
	ada := identity.WithPrincipal(context.Background(), identity.Principal{UserID: person, Role: identity.RoleMember})
	srv, err := service.CreateServer(admin, connectors.NewServer{
		Name: "tickets", Title: "Tickets", URL: "https://tickets.example/mcp", Auth: connectors.AuthToken,
	})
	if err != nil {
		t.Fatal(err)
	}
	own, err := service.Create(ada, connectors.NewConnector{ServerID: srv.ID, Scope: connectors.ScopePerson})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.ConnectWithToken(ada, connectors.TokenConnection{ServerID: srv.ID, Side: connectors.SidePerson, Token: "secret-key"}); err != nil {
		t.Fatal(err)
	}
	google := connectors.Connection{ID: uuid.NewV7(), ServerID: srv.ID, Side: connectors.SidePerson, OwnerID: person, Account: "ada@example.org", Subject: "1234"}
	if _, err := store.SaveConnection(t.Context(), google, connectors.Event{}); err != nil {
		t.Fatal(err)
	}
	part := httpapi.Personal(service)
	if part.Stage != module.StageData {
		t.Error("connectors record the person and act in nobody's name: they erase after the core")
	}
	got := moduletest.Export(t, connectors.ModuleName, part, person)
	if len(got.Connectors) != 1 || got.Connectors[0].Server != "tickets" || len(got.ConnectorConnections) != 2 ||
		got.ConnectorConnections[0].Url != "https://tickets.example/mcp" ||
		!slices.ContainsFunc(got.ConnectorConnections, func(c api.ExportedConnection) bool { return c.Account == "ada@example.org" && c.Subject == "1234" }) {
		t.Fatalf("exported %+v %+v", got.Connectors, got.ConnectorConnections)
	}
	if err := part.Erase(t.Context(), module.Erasure{Person: person}); err != nil {
		t.Fatal(err)
	}
	if got = moduletest.Export(t, connectors.ModuleName, part, person); len(got.Connectors) != 0 || len(got.ConnectorConnections) != 0 {
		t.Errorf("after the erasure %+v %+v", got.Connectors, got.ConnectorConnections)
	}
	if !slices.Equal(store.Removed(), []uuid.UUID{own.ID}) {
		t.Errorf("removed %v, want the person's connector", store.Removed())
	}
}
