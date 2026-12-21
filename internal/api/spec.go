// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package api

import (
	"cmp"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/getkin/kin-openapi/openapi3"

	apispec "github.com/data-insights-ai/aiyori/api"
)

// BasePath is the servers' URL every path of the contract is under.
const BasePath = "/api/v1"

// GetSpec parses the embedded contract (api/openapi.yaml). Each operation
// id is given the name the generated server passes to strict middleware
// ("listUsers" becomes "ListUsers"), as oapi-codegen's own embedded copy
// did, so a middleware can look an operation up by that name. Parsed once
// per process and shared: the router, the scopes, the limits and the MCP
// catalog only read it, and a parse is a third of a second under -race,
// which every app a test builds paid again.
var GetSpec = sync.OnceValues(func() (*openapi3.T, error) { return parse(openapi3.NewLoader()) })

func parse(loader *openapi3.Loader) (*openapi3.T, error) {
	spec, err := loader.LoadFromData(apispec.YAML)
	if err != nil {
		return nil, fmt.Errorf("parse api/openapi.yaml: %w", err)
	}
	for _, item := range spec.Paths.Map() {
		for _, op := range item.Operations() {
			op.OperationID = goName(op.OperationID)
		}
	}
	return spec, nil
}

// goName upper-cases the first letter, which is all oapi-codegen changes in
// this contract's camelCase operation ids.
func goName(id string) string {
	r, size := utf8.DecodeRuneInString(id)
	return string(unicode.ToUpper(r)) + id[size:]
}

// OperationScope is an operation's area and level as an ordinary scope:
// "<tag>:read" for GET, "<tag>:write" for every other method. The
// operation has one tag.
func OperationScope(method string, op *openapi3.Operation) string {
	if method == http.MethodGet {
		return op.Tags[0] + ":read"
	}
	return op.Tags[0] + ":write"
}

// AdminScope is the admin scope that goes with an ordinary scope:
// "<tag>:admin-read" or "<tag>:admin-write" (identity.AdminScope names the
// same).
func AdminScope(scope string) string {
	area, level, _ := strings.Cut(scope, ":")
	return area + ":admin-" + level
}

// Scope is the API key scope an operation needs (ADR 0009): its
// OperationScope, or for x-permission admin that area's AdminScope; for
// an operation with x-runtime-scopes the alternatives of Scopes, joined
// by " or ", as people read it.
func Scope(method string, op *openapi3.Operation) string {
	if alternatives := Scopes(method, op); len(alternatives) > 1 {
		return strings.Join(alternatives, " or ")
	}
	return ownScope(method, op)
}

// Scopes are the scopes of which an API key needs one for an operation:
// its own scope, or for x-runtime-scopes, an operation on an agent of
// either runtime (ADR 0040), the scope of each area it names at the
// operation's level, the agent's runtime's, which its service checks.
func Scopes(method string, op *openapi3.Operation) []string {
	areas, _ := op.Extensions["x-runtime-scopes"].([]any)
	if len(areas) == 0 {
		return []string{ownScope(method, op)}
	}
	_, level, _ := strings.Cut(OperationScope(method, op), ":")
	out := make([]string, 0, len(areas))
	for _, a := range areas {
		area, _ := a.(string)
		out = append(out, area+":"+level)
	}
	return out
}

// ownScope is the scope of the operation's tag.
func ownScope(method string, op *openapi3.Operation) string {
	scope := OperationScope(method, op)
	if op.Extensions["x-permission"] == "admin" {
		return AdminScope(scope)
	}
	return scope
}

// Endpoint is a route a module or core serves outside the contract (MCP,
// A2A, AG-UI, OAuth), as its fragment or api/core.yaml lists it under
// x-endpoints, which the bundle keeps by the module's or core's name: what the route needs beyond an ordinary
// request is in Extensions (x-body-limit, x-stream, x-latency-excluded),
// who reaches it in Access (x-access).
type Endpoint struct {
	Module string
	Method string // upper case, as http.ServeMux patterns name it
	// Path is under the servers' URL, /api/v1, but for AccessInternal: a
	// path of the internal port.
	Path       string
	Access     string
	Extensions map[string]any
}

// The accesses of an endpoint (x-access): an API key, which the api
// checks; a request without authentication that the module verifies (a
// signature); the work role on the api's internal port; a protocol
// endpoint without authentication whose protocol is its proof (OAuth's
// token, registration and revocation, docs/explanation/mcp-oauth.md), with per-address limits.
const (
	AccessKey      = "key"
	AccessSigned   = "signed"
	AccessInternal = "internal"
	AccessOpen     = "open"
)

// Pattern is the endpoint's route as an http.ServeMux pattern.
func (e Endpoint) Pattern() string {
	if e.Access == AccessInternal {
		return e.Method + " " + e.Path
	}
	return e.Method + " " + BasePath + e.Path
}

// Endpoints are every module's endpoints, by module and route.
func Endpoints(spec *openapi3.T) []Endpoint {
	var out []Endpoint
	modules, _ := spec.Extensions["x-endpoints"].(map[string]any)
	for name, paths := range modules {
		items, _ := paths.(map[string]any)
		for path, item := range items {
			ops, _ := item.(map[string]any)
			for method, op := range ops {
				ext, _ := op.(map[string]any)
				access, _ := ext["x-access"].(string)
				out = append(out, Endpoint{Module: name, Method: strings.ToUpper(method), Path: path, Access: access, Extensions: ext})
			}
		}
	}
	slices.SortFunc(out, func(a, b Endpoint) int {
		return cmp.Or(cmp.Compare(a.Module, b.Module), cmp.Compare(a.Path, b.Path), cmp.Compare(a.Method, b.Method))
	})
	return out
}

// SignedSpec is the contract with each signed endpoint (x-access signed)
// as an operation of its path, its references resolved: what the api
// checks such a request against once it verified (the contract's own
// limits), and what the API reference shows of them. The api's router
// and the scopes read GetSpec, which has none of them. Parsed once and
// shared, read only, as GetSpec.
var SignedSpec = sync.OnceValues(func() (*openapi3.T, error) { return signed(openapi3.NewLoader()) })

// ReferenceSpec is SignedSpec with each element's place in
// api/openapi.yaml (its Origin), by which the API reference orders the
// operations; the api leaves the places out, it does not use them.
func ReferenceSpec() (*openapi3.T, error) {
	loader := openapi3.NewLoader()
	loader.IncludeOrigin = true
	return signed(loader)
}

func signed(loader *openapi3.Loader) (*openapi3.T, error) {
	spec, err := parse(loader)
	if err != nil {
		return nil, err
	}
	for _, e := range Endpoints(spec) {
		if e.Access != AccessSigned {
			continue
		}
		raw, err := json.Marshal(e.Extensions)
		if err != nil {
			return nil, err
		}
		op := openapi3.NewOperation()
		if err := op.UnmarshalJSON(raw); err != nil {
			return nil, fmt.Errorf("endpoint %s: %w", e.Pattern(), err)
		}
		op.OperationID = goName(op.OperationID)
		op.Security = &openapi3.SecurityRequirements{} // no key or session: the module verifies it
		item := spec.Paths.Value(e.Path)
		if item == nil {
			item = &openapi3.PathItem{}
			spec.Paths.Set(e.Path, item)
		}
		item.SetOperation(e.Method, op)
	}
	if err := openapi3.NewLoader().ResolveRefsIn(spec, nil); err != nil {
		return nil, fmt.Errorf("resolve the signed endpoints: %w", err)
	}
	return spec, nil
}

// AnyScopes are x-any-scopes: scopes that each let a key call the
// operation in place of Scopes, for a collection over several modules'
// data (/proposals), whose service lets each reach its own module's part.
func AnyScopes(op *openapi3.Operation) []string {
	list, _ := op.Extensions["x-any-scopes"].([]any)
	out := make([]string, 0, len(list))
	for _, v := range list {
		if s, ok := v.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}
