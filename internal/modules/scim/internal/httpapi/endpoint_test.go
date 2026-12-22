// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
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
	"github.com/data-insights-ai/aiyori/internal/modules/scim"
	"github.com/data-insights-ai/aiyori/internal/modules/scim/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/scim/scimtest"
)

const base = "https://chat.example" + httpapi.Prefix

type world struct {
	*identitytest.Stack
	log        *audittest.Recorder
	scim       *provisioning.Service
	endpoint   *httpapi.Endpoint
	admin      context.Context
	adminID    uuid.UUID
	token      string
	groups     *groups.Service
	groupStore *groupstest.Store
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
	w.groupStore = groupstest.NewStore()
	w.groups = groups.NewService(groups.Ports{Store: w.groupStore, People: s.Service, Workspace: s.Service, Audit: log, Providers: w.scim})
	w.scim.SetGroups(w.groups)
	w.endpoint = httpapi.NewEndpoint(w.scim, w.groups, base, "https://chat.example/docs/", slog.New(slog.DiscardHandler))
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

// interrupted is the groups service of an endpoint that reads a group and
// then writes what it made of it: another request changes the group in
// between.
type interrupted struct {
	scim.Groups
	meanwhile func()
}

func (g interrupted) ManagedGroup(ctx context.Context, by identity.ProvisioningAccount, id uuid.UUID) (groups.Group, error) {
	out, err := g.Groups.ManagedGroup(ctx, by, id)
	g.meanwhile()
	return out, err
}

// A PATCH of a group applies its operations to the group as it is when it
// writes, so another PATCH that came between is not undone. That the group
// stays locked meanwhile, the groups module's integration test shows.
func TestAPatchOfAGroupUndoesNoOther(t *testing.T) {
	w := newWorld(t)
	do := w.do(w.token)
	ada := created(t, do, "/Users", `{"userName":"ada2@example.org","externalId":"u1","active":true}`)
	bob := created(t, do, "/Users", `{"userName":"bob2@example.org","externalId":"u2","active":true}`)
	group := created(t, do, "/Groups", `{"displayName":"Ops","externalId":"g1"}`)
	add := func(do scimtest.Do, id string) {
		status, out := do(http.MethodPatch, "/Groups/"+group, []byte(`{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],`+
			`"Operations":[{"op":"add","path":"members","value":[{"value":"`+id+`"}]}]}`))
		if status != http.StatusNoContent {
			t.Errorf("PATCH: %d %s", status, out)
		}
	}
	bobJoins := sync.OnceFunc(func() { add(do, bob) }) // meanwhile, or after when the PATCH reads nothing unlocked
	slow := *w
	slow.endpoint = httpapi.NewEndpoint(w.scim, interrupted{Groups: w.groups, meanwhile: bobJoins}, base, "", slog.New(slog.DiscardHandler))
	add(slow.do(w.token), ada)
	bobJoins()
	_, out := do(http.MethodGet, "/Groups/"+group, nil)
	if !bytes.Contains(out, []byte(ada)) || !bytes.Contains(out, []byte(bob)) {
		t.Errorf("the group %s lost a member", out)
	}
}

// created makes a resource and returns its id.
func created(t *testing.T, do scimtest.Do, path, body string) string {
	t.Helper()
	status, out := do(http.MethodPost, path, []byte(body))
	var res struct{ ID string }
	if err := json.Unmarshal(out, &res, json.MatchCaseInsensitiveNames(true)); err != nil || status != http.StatusCreated {
		t.Fatalf("POST %s: %d %s, %v", path, status, out, err)
	}
	return res.ID
}

// readApart is identity's provisioning for an endpoint that reads an
// account and then writes what it made of it, as interrupted is the groups'.
type readApart struct {
	scim.Provisioning
	meanwhile func()
}

func (p readApart) User(ctx context.Context, id uuid.UUID) (provisioning.Provisioned, error) {
	out, err := p.Provisioning.User(ctx, id)
	p.meanwhile()
	return out, err
}

// A PATCH of a person keeps what another PATCH changed meanwhile: a new
// name does not enable someone the provider just deactivated.
func TestAPatchOfAPersonUndoesNoOther(t *testing.T) {
	w := newWorld(t)
	do := w.do(w.token)
	bob := created(t, do, "/Users", `{"userName":"bob2@example.org","externalId":"u2","displayName":"Bob","active":true}`)
	patch := func(do scimtest.Do, path, value string) {
		status, out := do(http.MethodPatch, "/Users/"+bob, []byte(`{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],`+
			`"Operations":[{"op":"replace","path":"`+path+`","value":`+value+`}]}`))
		if status != http.StatusOK {
			t.Errorf("PATCH: %d %s", status, out)
		}
	}
	deactivated := sync.OnceFunc(func() { patch(do, "active", "false") })
	slow := *w
	slow.endpoint = httpapi.NewEndpoint(readApart{Provisioning: w.scim, meanwhile: deactivated}, w.groups, base, "", slog.New(slog.DiscardHandler))
	patch(slow.do(w.token), "displayName", `"Robert"`)
	deactivated()
	_, out := do(http.MethodGet, "/Users/"+bob, nil)
	if !bytes.Contains(out, []byte(`"active":false`)) || !bytes.Contains(out, []byte(`"Robert"`)) {
		t.Errorf("one PATCH undid the other: %s", out)
	}
}

const patchOp = `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[`

// A provider that deactivates someone always ends their access: for an
// admin or a compliance account the address and the link it sends along
// are not taken, but refuse nothing, whatever the request and the order
// of its operations. While the account stays active they are refused.
func TestADeactivationIsNeverRefusedForWhatItChangesBeside(t *testing.T) {
	const off = `{"op":"replace","path":"active","value":false}`
	for _, field := range []string{"userName", "externalId"} {
		sets := `{"op":"replace","path":"` + field + `","value":"new@example.org"}`
		full := map[string]string{"userName": "eva@example.org", "externalId": "u1"}
		full[field] = "new@example.org"
		put := `{"schemas":["urn:ietf:params:scim:schemas:core:2.0:User"],"userName":"` + full["userName"] + `","externalId":"` + full["externalId"] + `","active":`
		for name, c := range map[string]struct {
			method, body string
			status       int
		}{
			"PUT":                         {http.MethodPut, put + "false}", http.StatusOK},
			"PATCH, active first":         {http.MethodPatch, patchOp + off + "," + sets + "]}", http.StatusOK},
			"PATCH, active last":          {http.MethodPatch, patchOp + sets + "," + off + "]}", http.StatusOK},
			"PUT of an account to stay":   {http.MethodPut, put + "true}", http.StatusConflict},
			"PATCH of an account to stay": {http.MethodPatch, patchOp + sets + "]}", http.StatusConflict},
		} {
			for _, role := range []identity.Role{identity.RoleAdmin, identity.RoleCompliance} {
				t.Run(field+" "+name+" "+string(role), func(t *testing.T) { sentForEva(t, role, c.method, c.body, c.status) })
			}
		}
	}
}

// A provider may leave out what it does not change, or send a userName
// that is no address, when it deactivates someone; a create and an account
// to stay need both.
func TestADeactivationNeedsNoIDOrAddress(t *testing.T) {
	const user = `{"schemas":["urn:ietf:params:scim:schemas:core:2.0:User"]`
	for name, c := range map[string]struct{ method, body string }{
		"PUT without externalId":           {http.MethodPut, user + `,"userName":"eva@example.org","active":false}`},
		"PUT with a userName of no mail":   {http.MethodPut, user + `,"userName":"eva","externalId":"u1","active":false}`},
		"PUT of active alone":              {http.MethodPut, user + `,"active":"False"}`},
		"PATCH that removes the id":        {http.MethodPatch, patchOp + `{"op":"remove","path":"externalId"},{"op":"replace","path":"active","value":false}]}`},
		"PATCH to a userName of no mail":   {http.MethodPatch, patchOp + `{"op":"replace","value":{"userName":"eva","active":false}}]}`},
		"PATCH to an address and no value": {http.MethodPatch, patchOp + `{"op":"replace","value":{"userName":"","active":false}}]}`},
	} {
		t.Run(name, func(t *testing.T) { sentForEva(t, identity.RoleMember, c.method, c.body, http.StatusOK) })
	}
	for name, body := range map[string]string{
		"no externalId":       user + `,"userName":"eva@example.org","active":true}`,
		"a userName, no mail": user + `,"userName":"eva","externalId":"u1"}`,
	} {
		t.Run("to stay, "+name, func(t *testing.T) { sentForEva(t, identity.RoleMember, http.MethodPut, body, http.StatusBadRequest) })
	}
	w := newWorld(t)
	if status, out := w.do(w.token)(http.MethodPost, "/Users", []byte(user+`,"userName":"eva@example.org","active":false}`)); status != http.StatusBadRequest {
		t.Errorf("a create without externalId: %d %s", status, out)
	}
}

// sentForEva sends the request for Eva, who has role, and checks that she
// is disabled when it goes, and that her address and link stay.
func sentForEva(t *testing.T, role identity.Role, method, body string, want int) {
	w := newWorld(t)
	do := w.do(w.token)
	eva := created(t, do, "/Users", `{"userName":"eva@example.org","externalId":"u1","active":true}`)
	id := uuid.MustParse(eva)
	if _, err := w.Accounts.SetRole(w.admin, id, role); err != nil {
		t.Fatal(err)
	}
	status, out := do(method, "/Users/"+eva, []byte(body))
	if status != want {
		t.Errorf("%d %s, want %d", status, out, want)
	}
	u, err := w.Store.UserByID(t.Context(), id)
	if err != nil || u.Email != "eva@example.org" || u.Disabled != (want == http.StatusOK) {
		t.Errorf("the account %+v, %v", u, err)
	}
	links, err := w.Store.SignOnLinksOfUser(t.Context(), id)
	if err != nil || len(links) != 1 || links[0].Subject != "u1" {
		t.Errorf("the links %+v, %v; want the old one", links, err)
	}
}

// Someone the provider deletes leaves its groups with the account: they
// are not listed to it, the linked channels hear of it, and whoever gets
// the address next starts in none.
func TestADeletedPersonLeavesTheProvidersGroups(t *testing.T) {
	w := newWorld(t)
	do := w.do(w.token)
	const eva = `{"userName":"eva@example.org","externalId":"u1","active":true}`
	left, bob := created(t, do, "/Users", eva), created(t, do, "/Users", `{"userName":"bob2@example.org","externalId":"u2","active":true}`)
	ops := created(t, do, "/Groups", `{"displayName":"Ops","externalId":"g1","members":[{"value":"`+left+`"},{"value":"`+bob+`"}]}`)
	if status, out := do(http.MethodDelete, "/Users/"+left, nil); status != http.StatusNoContent {
		t.Fatalf("DELETE: %d %s", status, out)
	}
	gone := groupstest.Event(uuid.MustParse(ops), uuid.MustParse(left), false)
	if events := w.groupStore.MemberEvents(); !slices.Contains(events, gone) {
		t.Errorf("the events %+v lack the removal", events)
	}
	if e := w.log.Entries(); !slices.ContainsFunc(e, func(e audit.Entry) bool {
		return e.Action == audit.GroupUpdated && e.Target == "groups/"+ops && e.Actor != (uuid.UUID{})
	}) {
		t.Errorf("the audit log %+v does not name the group", e)
	}
	if back := created(t, do, "/Users", eva); back != left {
		t.Fatalf("the address came back as %s, want %s", back, left)
	}
	_, out := do(http.MethodGet, "/Groups/"+ops, nil)
	if bytes.Contains(out, []byte(left)) || !bytes.Contains(out, []byte(bob)) {
		t.Errorf("the group %s, want Bob only", out)
	}
}

// Someone an earlier release deleted is still stored in the groups: they
// are not listed to the provider, and coming back they start in none.
func TestAPersonDeletedBeforeIsOutOfTheGroups(t *testing.T) {
	w := newWorld(t)
	do := w.do(w.token)
	const eva = `{"userName":"eva@example.org","externalId":"u1","active":true}`
	left := created(t, do, "/Users", eva)
	ops := created(t, do, "/Groups", `{"displayName":"Ops","externalId":"g1","members":[{"value":"`+left+`"}]}`)
	w.scim.SetGroups(nil) // as the release before removed them
	if status, out := do(http.MethodDelete, "/Users/"+left, nil); status != http.StatusNoContent {
		t.Fatalf("DELETE: %d %s", status, out)
	}
	w.scim.SetGroups(w.groups)
	for _, when := range []string{"deleted", "back"} {
		_, out := do(http.MethodGet, "/Groups/"+ops, nil)
		if bytes.Contains(out, []byte(left)) {
			t.Errorf("%s, the group lists them: %s", when, out)
		}
		if when == "deleted" {
			created(t, do, "/Users", eva)
		}
	}
}
