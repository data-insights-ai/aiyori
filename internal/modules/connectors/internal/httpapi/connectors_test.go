// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/connectorstest"
)

// The admin adds a server, lets channels use the organization's
// connection, binds it, signs the organization in and disconnects it; no
// answer carries a token.
func TestAConnectorIsAddedBoundAndConnectedThroughTheAPI(t *testing.T) {
	remote := &connectorstest.Remote{
		Auth: connectors.Authorization{
			Issuer: "https://auth.example", AuthorizationEndpoint: "https://auth.example/authorize", TokenEndpoint: "https://auth.example/token",
			Resource: "https://drive.example/mcp", IssParameter: true, MetadataDocuments: true,
		},
		Tokens: connectors.Tokens{Access: "secret-access", Refresh: "secret-refresh"},
	}
	h := newServerOn(t, remote)
	srv := decode[api.ConnectorServer](t, do(t, h, http.MethodPost, "/connector-servers", api.ConnectorServerRequest{
		Name: "drive", Title: "Drive", Url: "https://drive.example/mcp", Auth: api.ConnectorAuthOauth,
	}), http.StatusCreated)
	if srv.ChannelsUseOrganization || srv.Kind != api.ConnectorKindMcp || srv.Accesses == nil || len(srv.Accesses) != 0 {
		t.Errorf("a new server let channels use the organization's connection, or is no plain MCP server: %+v", srv)
	}
	if changed := decode[api.ConnectorServer](t, do(t, h, http.MethodPatch, "/connector-servers/"+srv.Id.String(),
		api.ConnectorServerChange{ChannelsUseOrganization: new(true)}), http.StatusOK); !changed.ChannelsUseOrganization {
		t.Errorf("changed %+v", changed)
	}
	bind := do(t, h, http.MethodPost, "/connectors", api.ConnectorRequest{ServerId: srv.Id, Scope: api.ConnectorScopeOrganization})
	bound := decode[api.Connector](t, bind, http.StatusCreated)
	if bound.ServerId != srv.Id || bound.OwnerId != nil {
		t.Errorf("connector %+v", bound)
	}
	if list := decode[api.ConnectorList](t, do(t, h, http.MethodGet, "/connectors?scope=organization", nil), http.StatusOK); len(list.Items) != 1 {
		t.Errorf("connectors %+v", list)
	}
	start := decode[api.SignOnRedirectTarget](t, do(t, h, http.MethodPost, "/connector-connections/sign-in", api.ConnectorSignInRequest{
		ServerId: srv.Id, Side: api.ConnectionSideOrganization,
	}), http.StatusOK)
	to, err := url.Parse(start.Url)
	if err != nil || to.Host != "auth.example" {
		t.Fatalf("redirect %q: %v", start.Url, err)
	}
	code, iss := "code", "https://auth.example"
	answer := api.ConnectorSignInAnswer{State: to.Query().Get("state"), Code: &code, Iss: &iss}
	finished := do(t, h, http.MethodPost, "/connector-connections/sign-in/finish", answer)
	if finished.Code != http.StatusOK || strings.Contains(finished.Body.String(), "secret") {
		t.Fatalf("finish %d %s", finished.Code, finished.Body)
	}
	list := do(t, h, http.MethodGet, "/connector-connections?side=organization", nil)
	connections := decode[api.ConnectorConnectionList](t, list, http.StatusOK)
	// A remote server's connection has no account and the organization's app.
	if len(connections.Items) != 1 || strings.Contains(list.Body.String(), "secret") ||
		connections.Items[0].Account != "" || connections.Items[0].App != api.ConnectorAppOrganization || connections.Items[0].Accesses == nil {
		t.Fatalf("connections %s", list.Body)
	}
	again := decode[api.ConnectorProblem](t, do(t, h, http.MethodPost, "/connector-connections/sign-in/finish", answer), http.StatusUnprocessableEntity)
	if again.Reason != api.ConnectorProblemReasonSignIn {
		t.Errorf("a second finish %+v", again)
	}
	if rec := do(t, h, http.MethodDelete, "/connector-connections/"+connections.Items[0].Id.String(), nil); rec.Code != http.StatusNoContent {
		t.Errorf("disconnect %d", rec.Code)
	}
	client := decode[map[string]any](t, do(t, h, http.MethodGet, "/connector-client", nil), http.StatusOK)
	if client["client_id"] != "https://chat.example/api/v1/connector-client" || client["token_endpoint_auth_method"] != "none" {
		t.Errorf("client metadata %+v", client)
	}
	if rec := do(t, h, http.MethodDelete, "/connector-servers/"+srv.Id.String(), nil); rec.Code != http.StatusNoContent {
		t.Errorf("delete server %d", rec.Code)
	}
}

// A built-in connector comes with Aiyori: no admin adds one.
func TestNoAdminAddsABuiltInConnector(t *testing.T) {
	h := newServerOn(t, &connectorstest.Remote{})
	builtin := api.ConnectorKindBuiltin
	if rec := do(t, h, http.MethodPost, "/connector-servers", api.ConnectorServerRequest{
		Name: "google", Title: "Google", Url: "https://google.example", Kind: &builtin, Auth: api.ConnectorAuthNone,
	}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("an admin added a built-in connector: %d %s", rec.Code, rec.Body)
	}
}
