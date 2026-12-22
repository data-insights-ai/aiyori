// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// challenge words the step-up as rho-kit's oauth2 server does, which the
// endpoint is given (Settings.InsufficientScope).
func challenge(scopes []string) string {
	return `Bearer error="insufficient_scope", scope="` + strings.Join(scopes, " ") + `", resource_metadata="https://chat.example/meta"`
}

// calling answers like a tool call that needs scope.
func calling(scope string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if lacksScope(r.Context(), scope) {
			_, _ = w.Write([]byte(`{"result":{"isError":true}}`))
			return
		}
		_, _ = w.Write([]byte(`{"result":{}}`))
	})
}

func serve(t *testing.T, p identity.Principal, scope string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	r := httptest.NewRequestWithContext(identity.WithPrincipal(context.Background(), p), http.MethodPost, "/api/v1/mcp", nil)
	apitest.Validated(t, withStepUp(calling(scope), newOps(nil, nil, Settings{MaxCalls: 1, InsufficientScope: challenge})), "").ServeHTTP(rec, r)
	return rec
}

// A connected tool lacking a scope is asked to sign in again for it (MCP
// step-up, docs/explanation/mcp-oauth.md); a key gets the refusal as its tool result, as no
// client can widen a key.
func TestAGrantLackingAScopeGetsInsufficientScope(t *testing.T) {
	grant := identity.Principal{UserID: uuid.New(), KeyID: uuid.New(), Client: "tool", Scopes: []string{identity.ScopeChatRead}}
	rec := serve(t, grant, identity.ScopeChatWrite)
	got := rec.Header().Get("WWW-Authenticate")
	if want := challenge([]string{identity.ScopeChatRead, identity.ScopeChatWrite}); rec.Code != http.StatusForbidden || got != want {
		t.Errorf("a grant lacking chat:write: %d %q, want the authorization server's %q", rec.Code, got, want)
	}
	if rec := serve(t, grant, identity.ScopeChatRead); rec.Code != http.StatusOK || rec.Body.String() != `{"result":{}}` {
		t.Errorf("a grant with the scope: %d %s", rec.Code, rec.Body)
	}
	key := grant
	key.Client = ""
	if rec := serve(t, key, identity.ScopeChatWrite); rec.Code != http.StatusOK || rec.Header().Get("WWW-Authenticate") != "" {
		t.Errorf("a key lacking the scope: %d %q, want the tool result", rec.Code, rec.Header().Get("WWW-Authenticate"))
	}
}

// toolWorld is an endpoint with one task tool, send_message, that calls
// postMessage and may call openDirectChannel, or the operation call names;
// it counts what reached the API.
type toolWorld struct {
	h       http.Handler
	reached int
	call    string
}

func newToolWorld(t *testing.T) *toolWorld {
	t.Helper()
	w := &toolWorld{call: "postMessage"}
	catalog := []Tool{
		{Name: "postMessage", Method: http.MethodPost, Path: "/channels/x/messages", Scope: identity.ScopeChatWrite, Scopes: []string{identity.ScopeChatWrite}},
		{Name: "openDirectChannel", Method: http.MethodPost, Path: "/channels/direct", Scope: identity.ScopeChatWrite, Scopes: []string{identity.ScopeChatWrite}},
		{Name: "listDirectory", Method: http.MethodGet, Path: "/directory", Scope: identity.ScopeIdentityRead, Scopes: []string{identity.ScopeIdentityRead}},
	}
	tasks := func(o *Ops, logger *slog.Logger) []TaskTool {
		type in struct {
			Text string `json:"text"`
		}
		send := TaskTool{
			Name: "send_message", Description: "Send.",
			Register: Handler(logger, func(ctx context.Context, _ in) (struct{}, error) {
				_, err := o.Do(ctx, w.call, nil)
				return struct{}{}, err
			}),
		}
		send.Title, send.Needs, send.May = "Send", []string{"postMessage"}, []string{"openDirectChannel"}
		return []TaskTool{send}
	}
	api := http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) { w.reached++; rw.WriteHeader(http.StatusNoContent) })
	h, err := New(catalog, api, Settings{
		Tasks: tasks, Allows: func(context.Context, Tool) bool { return true }, MaxAnswer: 1 << 10, MaxFile: 1 << 10,
		MaxTransfers: 1, MaxCalls: 5, MaxRequest: 1 << 20, Logger: slog.New(slog.DiscardHandler), InsufficientScope: challenge,
	})
	if err != nil {
		t.Fatal(err)
	}
	w.h = apitest.Validated(t, h, "")
	return w
}

// send calls send_message as p with a text of size bytes.
func (w *toolWorld) send(t *testing.T, p identity.Principal, size int) *httptest.ResponseRecorder {
	t.Helper()
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"send_message","arguments":{"text":"` + strings.Repeat("a", size) + `"}}}`
	r := httptest.NewRequestWithContext(identity.WithPrincipal(t.Context(), p), http.MethodPost, "/api/v1/mcp", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	rec := httptest.NewRecorder()
	w.h.ServeHTTP(rec, r)
	return rec
}

// A connected tool lacking a scope of an operation the task tool may call
// is refused before any of them runs, however large the call, so the call
// after the person's consent does not write twice.
func TestATaskToolLackingAScopeRunsNothing(t *testing.T) {
	w := newToolWorld(t)
	grant := identity.Principal{UserID: uuid.New(), KeyID: uuid.New(), Client: "tool", Scopes: []string{identity.ScopeChatRead}}
	for _, size := range []int{10, 70 << 10} {
		rec := w.send(t, grant, size)
		if got := rec.Header().Get("WWW-Authenticate"); rec.Code != http.StatusForbidden || w.reached != 0 ||
			!strings.Contains(got, `scope="chat:read chat:write"`) {
			t.Errorf("a grant lacking chat:write, %d bytes: %d %q, reached %d", size, rec.Code, got, w.reached)
		}
	}
	grant.Scopes = append(grant.Scopes, identity.ScopeChatWrite)
	if rec := w.send(t, grant, 70<<10); rec.Code != http.StatusOK || w.reached != 1 {
		t.Errorf("a grant with the scopes: %d %s, reached %d", rec.Code, rec.Body, w.reached)
	}
}

// A task tool calls only the operations its Offer declares, so the
// step-up above sees every scope it may need.
func TestATaskToolCallsOnlyWhatItDeclares(t *testing.T) {
	w := newToolWorld(t)
	w.call = "listDirectory"
	key := identity.Principal{UserID: uuid.New(), KeyID: uuid.New(), Scopes: []string{identity.ScopeChatWrite, identity.ScopeIdentityRead}}
	rec := w.send(t, key, 10)
	if w.reached != 0 || !strings.Contains(rec.Body.String(), `"isError":true`) {
		t.Errorf("an operation the tool does not declare: %d %s, reached %d", rec.Code, rec.Body, w.reached)
	}
}

// A grant with any one of an operation's scopes (x-any-scopes) lacks
// none, as REST lets it call; one with none is asked for the first.
func TestAGrantWithAnyOfTheScopesLacksNone(t *testing.T) {
	scopes := []string{identity.ScopeProposalsRead, identity.ScopeSkillRead}
	grant := identity.Principal{UserID: uuid.New(), KeyID: uuid.New(), Client: "tool", Scopes: []string{identity.ScopeSkillRead}}
	if lacksScope(identity.WithPrincipal(t.Context(), grant), scopes...) {
		t.Error("a grant with skill:read lacks a scope")
	}
	grant.Scopes = []string{identity.ScopeChatRead}
	if !lacksScope(identity.WithPrincipal(t.Context(), grant), scopes...) {
		t.Error("a grant with chat:read lacks none")
	}
}
