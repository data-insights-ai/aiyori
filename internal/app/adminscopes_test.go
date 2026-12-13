// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// adminKey issues the owner, an admin, a key with scopes and returns its
// token; one per set of scopes.
func (w keyWorld) adminKey(t *testing.T, keys map[string]string, scopes []string) string {
	t.Helper()
	slices.Sort(scopes)
	name := strings.Join(scopes, " ")
	if token, ok := keys[name]; ok {
		return token
	}
	session := identity.WithPrincipal(t.Context(), identity.Principal{UserID: w.owner, Role: identity.RoleAdmin, SessionID: uuid.NewV7(), SignedInAt: time.Now()})
	issued, err := w.app.parts.Keys.CreateMyAPIKey(session, identity.NewAPIKey{Name: "area", Scopes: scopes})
	if err != nil {
		t.Fatalf("key %v: %v", scopes, err)
	}
	keys[name] = issued.Token
	return issued.Token
}

// mcpName is the operation's name in MCP's call_api: the contract's.
func mcpName(id string) string {
	r, size := utf8.DecodeRuneInString(id)
	return string(unicode.ToLower(r)) + id[size:]
}

var pathParam = regexp.MustCompile(`\{[^}]+\}`)

// coreAdminReads are an admin read of each area the test app serves from
// memory (the feature modules' stores need PostgreSQL), which a key with
// that area's admin scope alone is let through to.
var coreAdminReads = map[string]bool{"ListUsers": true, "GetWorkspaceStatistics": true, "ListAuditEvents": true, "ListScimConnections": true}

// Every admin operation a key may call, over HTTP and through MCP: an
// admin's key with every ordinary scope and every area's admin scopes
// but this one's at this level is refused (403); with that one admin
// scope alone a read of each core area is let through (ADR 0009). The
// middleware table in identity/httpapi walks every operation both ways,
// those with x-admin-rights too.
func TestAnAdminKeyIsRefusedAnotherAreasAdminOperations(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	scopes, err := testScopes()
	if err != nil {
		t.Fatal(err)
	}
	a := areaWalk{w: w, all: scopes.Names(), keys: map[string]string{}, bodies: w.bodies()}
	walked := map[string]bool{}
	for path, item := range spec.Paths.Map() {
		for method, op := range item.Operations() {
			if op.Extensions["x-permission"] == "admin" && op.Extensions["x-api-key"] != false {
				own := api.Scope(method, op)
				walked[strings.SplitN(own, ":", 2)[0]] = true
				a.check(t, op.OperationID, method, path, own)
			}
		}
	}
	for _, want := range []string{"identity", "workspace", "audit", "integrations", "compliance", "billing", "connector", "scim"} {
		if !walked[want] {
			t.Errorf("no admin operation of %s walked", want)
		}
	}
}

// areaWalk calls admin operations with keys of the key world's owner.
type areaWalk struct {
	w      keyWorld
	all    []string
	keys   map[string]string
	bodies map[string]string
}

// check calls one admin operation that needs own, over HTTP and for a
// read through MCP.
func (a areaWalk) check(t *testing.T, id, method, path, own string) {
	t.Helper()
	others := a.w.adminKey(t, a.keys, slices.DeleteFunc(slices.Clone(a.all), func(s string) bool { return s == own }))
	target := pathParam.ReplaceAllString(path, uuid.NewV7().String())
	body, ok := a.bodies[id]
	if !ok && method != http.MethodGet && method != http.MethodDelete {
		body = "{}"
	}
	if rec := a.w.callWith(t, others, method, target, body); rec.Code != http.StatusForbidden {
		t.Errorf("%s over HTTP with every other admin scope: %d, want 403", id, rec.Code)
	}
	if method != http.MethodGet {
		return // MCP is walked with the reads, which change nothing
	}
	args := map[string]any{"operation": mcpName(id), "arguments": pathArgs(path)}
	if got := a.w.tool(t, others, "call_api", args); got["status"] != 403.0 {
		t.Errorf("%s through MCP with every other admin scope: %v, want 403", id, got)
	}
	if !coreAdminReads[id] {
		return
	}
	mine := a.w.adminKey(t, a.keys, []string{own})
	if rec := a.w.callWith(t, mine, method, target, body); rec.Code != http.StatusOK {
		t.Errorf("%s over HTTP with %s: %d %s", id, own, rec.Code, rec.Body)
	}
	if got := a.w.tool(t, mine, "call_api", args); got["status"] != 200.0 {
		t.Errorf("%s through MCP with %s: %v", id, own, got)
	}
}

// pathArgs names each of the path's parameters with a random id.
func pathArgs(path string) map[string]any {
	args := map[string]any{}
	for _, p := range pathParam.FindAllString(path, -1) {
		args[strings.Trim(p, "{}")] = uuid.NewV7().String()
	}
	return args
}

// Where an area's ordinary operations let admins do more (x-admin-rights),
// the area's admin scope decides too: an admin's key changes the topic
// of a channel it does not own with chat:admin-write, over HTTP and
// through MCP, and not with every other area's admin scopes.
func TestAnAdminKeyManagesAChannelOnlyWithChatsAdminScope(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	bob := identity.WithPrincipal(t.Context(), identity.Principal{UserID: w.bob, Role: identity.RoleMember, SessionID: uuid.NewV7(), SignedInAt: time.Now()})
	c, err := w.app.chatParts.Channels.CreateChannel(bob, channels.NewChannel{Name: "bobs", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	scopes, err := testScopes()
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]string{}
	others := w.adminKey(t, keys, slices.DeleteFunc(scopes.Names(), func(s string) bool { return s == identity.ScopeChatAdminWrite }))
	mine := w.adminKey(t, keys, []string{identity.ScopeChatWrite, identity.ScopeChatAdminWrite})
	path, body := "/channels/"+c.ID.String(), `{"topic":"by an admin"}`
	if rec := w.callWith(t, others, http.MethodPatch, path, body); rec.Code != http.StatusForbidden {
		t.Errorf("over HTTP with every other admin scope: %d", rec.Code)
	}
	if rec := w.callWith(t, mine, http.MethodPatch, path, body); rec.Code != http.StatusOK {
		t.Errorf("over HTTP with chat:admin-write: %d %s", rec.Code, rec.Body)
	}
	args := map[string]any{"operation": "updateChannel", "arguments": map[string]any{"channelId": c.ID.String(), "body": map[string]any{"topic": "through MCP"}}}
	if got := w.tool(t, others, "call_api", args); got["status"] != 403.0 {
		t.Errorf("through MCP with every other admin scope: %v", got)
	}
	if got := w.tool(t, mine, "call_api", args); got["status"] != 200.0 {
		t.Errorf("through MCP with chat:admin-write: %v", got)
	}
}

// The migration that splits the old admin scope gives a key only admin
// scopes the contract knows (identity's 00006, which lists every area's
// as of its release).
func TestTheAdminScopeMigrationGrantsKnownScopes(t *testing.T) {
	raw, err := os.ReadFile("../identity/postgres/migrations/00006_admin_scopes_per_area.sql")
	if err != nil {
		t.Fatal(err)
	}
	scopes, err := testScopes()
	if err != nil {
		t.Fatal(err)
	}
	granted := regexp.MustCompile(`'([a-z]+:admin-(?:read|write))'`).FindAllStringSubmatch(string(raw), -1)
	if len(granted) == 0 {
		t.Fatal("the migration grants no admin scope")
	}
	for _, m := range granted {
		if !slices.Contains(scopes.Names(), m[1]) {
			t.Errorf("the migration grants %s, which the contract does not list", m[1])
		}
	}
}
