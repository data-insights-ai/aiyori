// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// Tool is one operation of the contract as an agent calls it: through
// call_api and the task tools, which describe_api and llms.txt list.
type Tool struct {
	// Name is the operation id as the contract spells it (postMessage).
	Name string
	// Tag is the operation's tag, which groups it and names its scope.
	Tag string
	// Summary is the contract's one-line summary.
	Summary string
	// Description is what an agent reads: summary, description, scope
	// and what a key limited to channels may do.
	Description string
	Method      string
	// Path is the operation's path under BasePath, with {parameters}.
	Path string
	// Scope is the API key scope the operation needs (ADR 0009), as
	// people read it; Scopes are those of which it needs one (api.Scopes, then
	// x-any-scopes); a step-up asks for the first.
	Scope  string
	Scopes []string
	// Channels: a key limited to channels may call it (x-channels).
	Channels bool
	// Guests: a guest's key may call it (x-guests, docs/explanation/guests.md).
	Guests bool
	// InputSchema is a JSON Schema 2020-12 object: path and query
	// parameters, and "body" or, for a file, "content" in base64.
	InputSchema []byte

	params []param
	// binary: the request body is raw bytes, sent as "content".
	binary bool
	body   bool
	// transfer: it takes or answers a file, so a call holds a transfer slot.
	transfer bool
	// keyed: it takes an Idempotency-Key, which a call with the caller's
	// key sends (WithIdempotencyKey).
	keyed bool
}

type param struct {
	name  string
	in    string
	array bool
}

// BasePath is where the contract's paths live.
const BasePath = "/api/v1"

// Path is the endpoint's, as the module's fragment lists it (x-endpoints).
const Path = BasePath + "/mcp"

// Catalog is every operation an API key authenticates, as a tool, in the
// contract's order of tags and then by name. Operations that need a
// browser session (x-api-key false) and those that take no key (security
// is empty: health, avatars, logos, incoming webhooks) are left out.
func Catalog(spec *openapi3.T) ([]Tool, error) {
	var tools []Tool
	for path, item := range spec.Paths.Map() {
		for method, op := range item.Operations() {
			if !forKeys(op) {
				continue
			}
			tool, err := toolFor(spec, path, method, op, append(slices.Clone(item.Parameters), op.Parameters...))
			if err != nil {
				return nil, fmt.Errorf("operation %s: %w", op.OperationID, err)
			}
			tools = append(tools, tool)
		}
	}
	order := map[string]int{}
	for i, tag := range spec.Tags {
		order[tag.Name] = i
	}
	slices.SortFunc(tools, func(a, b Tool) int {
		return cmp.Or(cmp.Compare(order[a.Tag], order[b.Tag]), strings.Compare(a.Name, b.Name))
	})
	return tools, nil
}

func forKeys(op *openapi3.Operation) bool {
	if op.Extensions["x-api-key"] == false {
		return false
	}
	return op.Security == nil || len(*op.Security) > 0
}

func toolFor(spec *openapi3.T, path, method string, op *openapi3.Operation, params openapi3.Parameters) (Tool, error) {
	if len(op.Tags) != 1 {
		return Tool{}, errors.New("needs exactly one tag")
	}
	t := Tool{
		Name:     contractName(op.OperationID),
		Tag:      op.Tags[0],
		Summary:  op.Summary,
		Method:   method,
		Path:     path,
		Scope:    api.Scope(method, op),
		Scopes:   append(api.Scopes(method, op), api.AnyScopes(op)...),
		Channels: op.Extensions["x-channels"] == true,
		Guests:   op.Extensions["x-guests"] == true,
		keyed:    params.GetByInAndName(openapi3.ParameterInHeader, "Idempotency-Key") != nil,
	}
	t.Description = describe(t, op)
	schema, err := inputSchema(spec, op, params, &t)
	if err != nil {
		return Tool{}, err
	}
	t.InputSchema = schema
	t.transfer = t.binary || answersFile(op)
	return t, nil
}

// contractName undoes api.GetSpec's renaming to the generated Go name.
func contractName(id string) string {
	r, size := utf8.DecodeRuneInString(id)
	return string(unicode.ToLower(r)) + id[size:]
}

func describe(t Tool, op *openapi3.Operation) string {
	var b strings.Builder
	b.WriteString(t.Summary)
	if d := strings.TrimSpace(op.Description); d != "" {
		b.WriteString("\n\n" + d)
	}
	fmt.Fprintf(&b, "\n\n%s %s%s. Needs the API key scope %s", t.Method, BasePath, t.Path, t.Scope)
	if !t.Channels {
		b.WriteString("; not open to a key limited to channels")
	}
	b.WriteString(".")
	return b.String()
}

// answersFile reports whether a success of op answers anything but JSON.
func answersFile(op *openapi3.Operation) bool {
	for code, r := range op.Responses.Map() {
		if !strings.HasPrefix(code, "2") || r.Value == nil {
			continue
		}
		for media := range r.Value.Content {
			if media != "application/json" {
				return true
			}
		}
	}
	return false
}
