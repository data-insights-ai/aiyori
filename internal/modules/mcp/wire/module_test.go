// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"encoding/base64"
	"net/http"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/mcp"
	"github.com/data-insights-ai/aiyori/internal/modules/mcp/internal/httpapi"
)

// The fragment lists the endpoint's path for keys: POST with the body
// limit the endpoint reads, which holds the largest file in base64, and
// GET and DELETE, which it refuses as stateless.
func TestTheFragmentListsTheEndpoint(t *testing.T) {
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	var methods []string
	for _, e := range api.Endpoints(spec) {
		if e.Module != mcp.ModuleName {
			continue
		}
		methods = append(methods, e.Method)
		if e.Path != strings.TrimPrefix(httpapi.Path, httpapi.BasePath) || e.Access != api.AccessKey {
			t.Errorf("%s: access %q, the endpoint serves %s for keys", e.Pattern(), e.Access, httpapi.Path)
		}
		if limit, _ := e.Extensions["x-body-limit"].(float64); e.Method == http.MethodPost && int64(limit) != maxRequest {
			t.Errorf("x-body-limit %v, the endpoint reads %d", limit, maxRequest)
		}
	}
	if want := []string{http.MethodDelete, http.MethodGet, http.MethodPost}; !slices.Equal(slices.Sorted(slices.Values(methods)), want) {
		t.Errorf("methods %v, want %v", methods, want)
	}
	if base64.StdEncoding.EncodedLen(maxFile) >= maxRequest {
		t.Error("a tool call with the largest file in base64 does not fit its body limit")
	}
}

// The module builds its endpoint on the contract's catalog; each call
// counts against the limits, not the tool call.
func TestTheEndpointBuildsOnTheOperations(t *testing.T) {
	p, err := build(moduletest.Core(t))
	if err != nil || p.Endpoint == nil || !p.Endpoint.PerCall {
		t.Fatalf("%+v, %v", p.Endpoint, err)
	}
	if _, err := p.Endpoint.Serve(module.Calls{Operations: http.NotFoundHandler()}); err != nil {
		t.Error(err)
	}
}

// A tool on an agent of either runtime (x-runtime-scopes) is offered to a
// key holding either runtime's scope, never to one with neither.
func TestAnAgentToolIsOfferedForEitherRuntimesScope(t *testing.T) {
	tool := httpapi.Tool{Scope: "assistant:read or identity:read", Scopes: []string{identity.ScopeAssistantRead, identity.ScopeIdentityRead}}
	for scope, want := range map[string]bool{identity.ScopeAssistantRead: true, identity.ScopeIdentityRead: true, identity.ScopeAgentRead: false} {
		ctx := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), KeyID: uuid.NewV7(), Scopes: []string{scope}})
		got := keyAllows(ctx, tool)
		if got != want {
			t.Errorf("a key with %s: offered %v", scope, got)
		}
	}
}

// A tool over several modules' data (x-any-scopes) is offered to a key
// with any one module's scope, as REST lets it call the operation:
// listProposals to a key with only skill:read, not to one with chat:read.
func TestAToolOfAnyScopeIsOfferedForEachOfItsScopes(t *testing.T) {
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	tools, err := httpapi.Catalog(spec)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(tools, func(t httpapi.Tool) bool { return t.Name == "listProposals" })
	if i < 0 {
		t.Fatal("no listProposals")
	}
	for scope, want := range map[string]bool{identity.ScopeSkillRead: true, identity.ScopeProposalsRead: true, identity.ScopeChatRead: false} {
		ctx := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), KeyID: uuid.NewV7(), Scopes: []string{scope}})
		if got := keyAllows(ctx, tools[i]); got != want {
			t.Errorf("a key with %s: offered %v", scope, got)
		}
	}
}
