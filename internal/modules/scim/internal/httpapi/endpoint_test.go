// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/keys"
	"github.com/data-insights-ai/aiyori/internal/identity/provisioning"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/identity/signon/signontest"
	"github.com/data-insights-ai/aiyori/internal/modules/groups"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/groupstest"
	"github.com/data-insights-ai/aiyori/internal/modules/scim/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/scim/scimtest"
)

const base = "https://chat.example" + httpapi.Prefix

type world struct {
	*identitytest.Stack
	log      *audittest.Recorder
	scim     *provisioning.Service
	endpoint *httpapi.Endpoint
	admin    context.Context
	adminID  uuid.UUID
	token    string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	log := &audittest.Recorder{}
	s := identitytest.NewStack(t, identity.WithAudit(log))
	w := &world{Stack: s, log: log, scim: provisioning.New(s.Service, s.Store)}
	admin := s.Admin()
	w.admin, w.adminID = s.As(admin.Token), admin.User.ID
	signOns := signon.New(s.Service, s.Store, signon.WithFlow(&signontest.SignOnFlow{}, signontest.Secrets{}))
	p, err := signOns.CreateSignOnProvider(w.admin, signon.SignOnProviderChange{
		Name: new("Entra"), Issuer: new("https://login.example/tenant/v2.0"), ClientID: new("aiyori"), ClientSecret: new("s3cret"),
	})
	if err != nil {
		t.Fatal(err)
	}
	c, err := w.scim.Connect(w.admin, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.token = c.Token
	managed := groups.NewService(groups.Ports{Store: groupstest.NewStore(), People: s.Service, Workspace: s.Service, Audit: log, Providers: w.scim})
	w.endpoint = httpapi.NewEndpoint(w.scim, managed, base, "https://chat.example/docs/", slog.New(slog.DiscardHandler))
	return w
}

// do sends a request with token (none for "").
func (w *world) do(token string) scimtest.Do {
	return func(method, path string, body []byte) (int, []byte) {
		w.T.Helper()
		ctx := context.Background()
		if token != "" {
			var err error
			if ctx, err = w.AsKey(token); err != nil {
				w.T.Fatal(err)
			}
		}
		req := httptest.NewRequestWithContext(ctx, method, httpapi.Prefix+path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/scim+json")
		rec := httptest.NewRecorder()
		apitest.Validated(w.T, w.endpoint, api.BasePath).ServeHTTP(rec, req)
		if ct := rec.Header().Get("Content-Type"); ct != "application/scim+json" {
			w.T.Errorf("%s %s: Content-Type %q", method, path, ct)
		}
		out, _ := io.ReadAll(rec.Body)
		return rec.Code, out
	}
}

func TestTheRecordedSequencesOfOktaAndEntraReplay(t *testing.T) {
	for _, name := range scimtest.Sequences {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			scimtest.Replay(t, name, w.do(w.token))
		})
	}
}

func TestAKeyOfAnotherAccountIsRefused(t *testing.T) {
	w := newWorld(t)
	// Only a connection's own key carries the provisioning scopes.
	provisioningKey := identity.NewAPIKey{Name: "mine", Scopes: []string{identity.ScopeScimRead, identity.ScopeScimWrite}}
	_, err := keys.New(w.Service, w.Store).CreateMyAPIKey(w.admin, provisioningKey)
	if err == nil {
		t.Fatal("an admin's own key took the provisioning scopes")
	}
	other, err := keys.New(w.Service, w.Store).CreateMyAPIKey(w.admin, identity.NewAPIKey{
		Name: "mine", Scopes: []string{identity.ScopeScimAdminRead, identity.ScopeScimAdminWrite},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/Users", "/ServiceProviderConfig", "/ResourceTypes", "/Schemas"} {
		if status, body := w.do(other.Token)(http.MethodGet, path, nil); status != http.StatusForbidden {
			t.Fatalf("an admin's key, %s: %d %s", path, status, body)
		}
	}
	if status, _ := w.do("")(http.MethodGet, "/Groups", nil); status != http.StatusUnauthorized {
		t.Fatalf("no principal: %d", status)
	}
}

func TestEveryChangeIsAuditedWithTheServiceAccountAsActor(t *testing.T) {
	w := newWorld(t)
	scimtest.Replay(t, "entra-groups", w.do(w.token))
	connections, err := w.scim.Connections(w.admin)
	if err != nil {
		t.Fatal(err)
	}
	actor := connections[0].AccountID
	seen := map[audit.Action]bool{}
	for _, e := range w.log.Entries() {
		if e.Actor == actor {
			seen[e.Action] = true
		}
	}
	for _, want := range []audit.Action{audit.ScimUserCreated, audit.GroupCreated, audit.GroupUpdated, audit.GroupDeleted} {
		if !seen[want] {
			t.Errorf("no %s by the service account: %v", want, seen)
		}
	}
	if connections[0].LastSyncAt == nil {
		t.Error("the connection's state was not noted")
	}
}

func TestARefusedRequestIsTheConnectionsLastError(t *testing.T) {
	w := newWorld(t)
	if status, _ := w.do(w.token)(http.MethodPost, "/Users", []byte(`{"userName":"x@example.org"}`)); status != http.StatusBadRequest {
		t.Fatalf("status %d", status)
	}
	connections, _ := w.scim.Connections(w.admin)
	if got := connections[0].LastError; got != "400 externalId: required" {
		t.Fatalf("last error %q", got)
	}
}

// A group takes only accounts the provider manages: an admin it does not
// manage is refused as SCIM refuses a value, and the group is not made.
func TestAGroupOfAnAccountTheProviderDoesNotManageIsRefused(t *testing.T) {
	w := newWorld(t)
	body := `{"schemas":["urn:ietf:params:scim:schemas:core:2.0:Group"],` +
		`"displayName":"Admins","externalId":"g1","members":[{"value":"` + w.adminID.String() + `"}]}`
	status, out := w.do(w.token)(http.MethodPost, "/Groups", []byte(body))
	if status != http.StatusBadRequest ||
		!bytes.Contains(out, []byte(`"scimType":"invalidValue"`)) || !bytes.Contains(out, []byte("urn:ietf:params:scim:api:messages:2.0:Error")) {
		t.Fatalf("%d %s", status, out)
	}
	if status, out := w.do(w.token)(http.MethodGet, "/Groups", nil); status != http.StatusOK || !bytes.Contains(out, []byte(`"totalResults":0`)) {
		t.Fatalf("the groups after the refusal: %d %s", status, out)
	}
}
