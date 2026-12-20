// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/httpapi"
)

// areaCase is one operation a key may call, with what the scopes
// middleware should check of it.
type areaCase struct {
	id, operation, scope string
	admin                bool
}

// keyedCases are the operations of the contract a key may call.
func keyedCases(t *testing.T) []areaCase {
	t.Helper()
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	var out []areaCase
	for _, item := range spec.Paths.Map() {
		for method, op := range item.Operations() {
			if op.Extensions["x-api-key"] == false || op.Extensions["x-permission"] == "compliance" {
				continue
			}
			operation := api.OperationScope(method, op)
			if alternatives := api.Scopes(method, op); len(alternatives) > 1 {
				operation = alternatives[0] // x-runtime-scopes: the area of the scope held
			}
			out = append(out, areaCase{op.OperationID, operation, api.Scope(method, op), op.Extensions["x-permission"] == "admin"})
		}
	}
	return out
}

// Every area's admin rights are its own (ADR 0009). For each operation a
// key may call, an admin's key with every admin scope but that area's at
// that level is refused an admin operation and is no admin in the others;
// with that one scope it passes and is one. The middleware is the one
// place a key's area is set, for HTTP and for MCP, A2A and AG-UI, whose
// steps are operations too.
func TestAKeysAdminRightsAreItsAreas(t *testing.T) {
	scopes, err := httpapi.LoadScopes()
	if err != nil {
		t.Fatal(err)
	}
	var admins []string
	for _, name := range scopes.Names() {
		if identity.IsAdminScope(name) {
			admins = append(admins, name)
		}
	}
	areas := map[string]bool{}
	for _, c := range keyedCases(t) {
		own := api.AdminScope(c.operation)
		others := slices.DeleteFunc(slices.Clone(admins), func(s string) bool { return s == own })
		ordinary := []string{c.operation}
		if c.admin {
			ordinary = nil
		}
		acts, err := callAs(t, scopes, c.id, append(ordinary, others...))
		switch {
		case c.admin && !errors.Is(err, httpapi.ErrKeyNotAllowed):
			t.Errorf("%s (%s) with the other areas' admin scopes: %v, want refused", c.id, c.scope, err)
		case !c.admin && (err != nil || acts):
			t.Errorf("%s (%s) with the other areas' admin scopes: admin %v, %v", c.id, c.operation, acts, err)
		}
		if !slices.Contains(admins, own) {
			continue // the area has no admin rights at this level
		}
		areas[strings.SplitN(own, ":", 2)[0]] = true
		acts, err = callAs(t, scopes, c.id, append(ordinary, own))
		if err != nil || !acts {
			t.Errorf("%s with %s: admin %v, %v", c.id, own, acts, err)
		}
	}
	if len(areas) < 11 {
		t.Errorf("admin areas walked: %v", areas)
	}
}

// callAs calls operation through the scopes middleware as an admin's key
// with keyScopes, and reports whether the caller it hands on acts as admin.
func callAs(t *testing.T, scopes *httpapi.Scopes, operation string, keyScopes []string) (bool, error) {
	t.Helper()
	var acts bool
	pass := func(ctx context.Context, _ http.ResponseWriter, _ *http.Request, _ any) (any, error) {
		p, err := identity.PrincipalFrom(ctx)
		acts = err == nil && p.ActsAsAdmin()
		return nil, nil
	}
	p := identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin, KeyID: uuid.NewV7(), Scopes: keyScopes}
	_, err := scopes.Middleware()(pass, operation)(identity.WithPrincipal(t.Context(), p), nil, nil, nil)
	return acts, err
}

// A caller that comes in with an area keeps none: the middleware sets the
// operation's, so admin rights from one step never carry into the next
// (an MCP tool call is several operations in one context).
func TestTheMiddlewareSetsTheAreaOfEachOperation(t *testing.T) {
	scopes, err := httpapi.LoadScopes()
	if err != nil {
		t.Fatal(err)
	}
	var acts bool
	pass := func(ctx context.Context, _ http.ResponseWriter, _ *http.Request, _ any) (any, error) {
		p, _ := identity.PrincipalFrom(ctx)
		acts = p.ActsAsAdmin()
		return nil, nil
	}
	p := identity.Principal{
		UserID: uuid.NewV7(), Role: identity.RoleAdmin, KeyID: uuid.NewV7(), Scopes: []string{identity.ScopeChatRead, identity.ScopeIdentityAdminWrite},
	}
	ctx := identity.WithPrincipal(t.Context(), p.ForOperation(identity.ScopeIdentityWrite))
	if _, err := scopes.Middleware()(pass, "ListChannelMembers")(ctx, nil, nil, nil); err != nil || acts {
		t.Errorf("a chat read after an identity change: admin %v, %v", acts, err)
	}
}

// TestTheScopeConstantsAreTheContracts holds identity's Scope constants,
// which the code checks, to the scopes the contract derives: one for
// each, none it lacks, so a renamed or removed tag cannot leave a check
// on a scope no key can carry.
func TestTheScopeConstantsAreTheContracts(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "../scopes.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var constants []string
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			for _, value := range spec.(*ast.ValueSpec).Values {
				name, err := strconv.Unquote(value.(*ast.BasicLit).Value)
				if err != nil {
					t.Fatal(err)
				}
				constants = append(constants, name)
			}
		}
	}
	scopes, err := httpapi.LoadScopes()
	if err != nil {
		t.Fatal(err)
	}
	contract := scopes.Names()
	slices.Sort(constants)
	slices.Sort(contract)
	if !slices.Equal(constants, contract) {
		t.Errorf("identity's Scope constants %v, the contract's scopes %v", constants, contract)
	}
}

// An operation on an agent of either runtime (x-runtime-scopes, ADR 0040)
// takes the scope of either runtime, and no agent scope: its service
// checks the one of the agent it acts on.
func TestAnAgentOperationTakesEitherRuntimesScope(t *testing.T) {
	scopes, err := httpapi.LoadScopes()
	if err != nil {
		t.Fatal(err)
	}
	for _, held := range [][]string{{identity.ScopeAssistantWrite}, {identity.ScopeIdentityWrite}} {
		_, err := callAs(t, scopes, "CreateAgent", held)
		if err != nil {
			t.Errorf("createAgent with %v: %v", held, err)
		}
	}
	_, err = callAs(t, scopes, "CreateAgent", []string{identity.ScopeAgentWrite})
	if !errors.Is(err, httpapi.ErrKeyNotAllowed) {
		t.Errorf("createAgent with agent:write alone: %v", err)
	}
}

// A key that held the scope of an operation /proposals replaced (such as
// assistant:read and assistant:write for an agent's calls over A2A or
// AG-UI) still calls its replacement, as one with the proposals' scopes
// does; a key with neither does not (x-any-scopes).
func TestAModulesScopeCallsTheProposalsAsTheProposalsScopesDo(t *testing.T) {
	scopes, err := httpapi.LoadScopes()
	if err != nil {
		t.Fatal(err)
	}
	pass := func(context.Context, http.ResponseWriter, *http.Request, any) (any, error) { return nil, nil }
	for _, c := range []struct {
		operation string
		scopes    []string
		ok        bool
	}{
		{"ListProposals", []string{identity.ScopeProposalsRead}, true},
		{"ListProposals", []string{identity.ScopeAssistantRead}, true},
		{"GetProposal", []string{identity.ScopeSkillRead}, true},
		{"ListProposals", []string{identity.ScopeChatRead}, false},
		{"AcceptProposal", []string{identity.ScopeAssistantWrite, identity.ScopeAssistantConfirmationWrite}, true},
		{"AcceptProposal", []string{identity.ScopeProposalsWrite}, true},
		{"RejectProposal", []string{identity.ScopeMemoryWrite}, true},
		{"RejectProposal", []string{identity.ScopeChatWrite}, false},
	} {
		p := identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleMember, KeyID: uuid.NewV7(), Scopes: c.scopes}
		_, err := scopes.Middleware()(pass, c.operation)(identity.WithPrincipal(t.Context(), p), nil, nil, nil)
		if (err == nil) != c.ok {
			t.Errorf("%s with %v: %v, want allowed %v", c.operation, c.scopes, err, c.ok)
		}
	}
}
