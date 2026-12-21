// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package apidocs

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// operation is one operation of the contract with what its page shows.
type operation struct {
	Name, Tag, Method, Path, Scope string
	// Base is the servers' URL the Path is under.
	Base   string
	Op     *openapi3.Operation
	Params openapi3.Parameters
}

// operations is every operation of the contract, by the contract's order
// of tags and then by its place in the contract; one without a place (a
// signed endpoint, or a contract loaded without origins) follows by name.
// An operation without a tag or without a summary or description is an
// error: it would have an empty section.
func operations(spec *openapi3.T) ([]operation, error) {
	var ops []operation
	var errs []error
	for p, item := range spec.Paths.Map() {
		for method, op := range item.Operations() {
			name := contractName(op.OperationID)
			switch {
			case len(op.Tags) != 1:
				errs = append(errs, fmt.Errorf("operation %s: needs exactly one tag", name))
				continue
			case strings.TrimSpace(op.Summary) == "" && strings.TrimSpace(op.Description) == "":
				errs = append(errs, fmt.Errorf("operation %s: has no description", name))
				continue
			}
			ops = append(ops, operation{
				Name: name, Tag: op.Tags[0], Method: method, Base: BasePath(spec), Path: p, Scope: api.Scope(method, op), Op: op,
				Params: append(slices.Clone(item.Parameters), op.Parameters...),
			})
		}
	}
	order := map[string]int{}
	for i, t := range spec.Tags {
		order[t.Name] = i
	}
	slices.SortFunc(ops, func(a, b operation) int {
		return cmp.Or(cmp.Compare(order[a.Tag], order[b.Tag]), cmp.Compare(line(a.Op), line(b.Op)), strings.Compare(a.Name, b.Name))
	})
	return ops, errors.Join(errs...)
}

// line is the operation's line in the contract; one without a place comes
// after every other.
func line(op *openapi3.Operation) int {
	if op.Origin == nil || op.Origin.Key == nil {
		return math.MaxInt
	}
	return op.Origin.Key.Line
}

// BasePath is the servers' URL the contract's paths are under, "" for
// none.
func BasePath(spec *openapi3.T) string {
	if len(spec.Servers) == 0 {
		return ""
	}
	return spec.Servers[0].URL
}

// OperationTags maps each operation's name to its tag, whose page
// reference/api/<tag>.md holds it under the anchor of its name, for the
// pages that link to it.
func OperationTags(spec *openapi3.T) (map[string]string, error) {
	ops, err := operations(spec)
	tags := map[string]string{}
	for _, o := range ops {
		tags[o.Name] = o.Tag
	}
	return tags, err
}

// public reports whether the operation takes no key or session.
func (o operation) public() bool { return o.Op.Security != nil && len(*o.Op.Security) == 0 }

// access says how the operation is authenticated.
func (o operation) access() string {
	switch {
	case o.public():
		return "none (public)"
	case o.Op.Extensions["x-api-key"] == false:
		return "a browser session only, as it creates or restores access"
	case o.Op.Extensions["x-channels"] == true:
		return "a session or an API key, also one limited to channels"
	}
	return "a session or an API key, not one limited to channels"
}

// schemas is the schemas page as a tag's page links it.
const schemas = "schemas.md"

// operationSection is an operation's section of its tag's page, under the
// anchor of its name, so /reference/api/<tag>#<name> leads to it.
func operationSection(b *strings.Builder, o operation) {
	fmt.Fprintf(b, "## %s {#%s}\n\n%s\n\n", o.Name, o.Name, Prose(o.Op.Summary))
	if d := Prose(o.Op.Description); d != "" {
		b.WriteString(d + "\n\n")
	}
	fmt.Fprintf(b, "- `%s %s%s`, scope `%s`\n- Authentication: %s\n", o.Method, o.Base, o.Path, o.Scope, o.access())
	if who, ok := o.Op.Extensions["x-permission"].(string); ok {
		fmt.Fprintf(b, "- Who may call it: %s\n", Prose(who))
	}
	b.WriteString("\n")
	parameters(b, o.Params)
	body := requestBody(b, o.Op)
	responses(b, o.Op)
	if o.public() || o.Op.Extensions["x-api-key"] == false {
		if body != "" {
			fmt.Fprintf(b, "Example body:\n\n```json\n%s\n```\n\n", body)
		}
		return
	}
	curl(b, o, body)
}

func parameters(b *strings.Builder, params openapi3.Parameters) {
	if len(params) == 0 {
		return
	}
	b.WriteString("### Parameters\n\n| Name | In | Type | Required | Description |\n|---|---|---|---|---|\n")
	for _, p := range params {
		v := p.Value
		if v == nil {
			continue
		}
		fmt.Fprintf(b, "| `%s` | %s | %s | %s | %s |\n", v.Name, v.In, typeOf(v.Schema, schemas), YesNo(v.Required), Cell(v.Description))
	}
	b.WriteString("\n")
}

// requestBody writes the request body's media types and schemas and returns
// its JSON example for the example call, or "" when it takes no JSON.
func requestBody(b *strings.Builder, op *openapi3.Operation) string {
	if op.RequestBody == nil || op.RequestBody.Value == nil {
		return ""
	}
	rb := op.RequestBody.Value
	b.WriteString("### Request body\n\n")
	if d := Prose(rb.Description); d != "" {
		b.WriteString(d + "\n\n")
	}
	ex := ""
	for _, media := range sortedKeys(rb.Content) {
		mt := rb.Content[media]
		fmt.Fprintf(b, "`%s`, required: %s, %s\n\n", media, YesNo(rb.Required), typeOf(mt.Schema, schemas))
		if media == "application/json" {
			ex = exampleJSON(mt.Schema)
		}
	}
	return ex
}

// responses writes the responses with the schema of each body. No example:
// one made from the types says less than the schema's table it links.
func responses(b *strings.Builder, op *openapi3.Operation) {
	b.WriteString("### Responses\n\n| Status | Description | Body |\n|---|---|---|\n")
	for _, code := range sortedKeys(op.Responses.Map()) {
		r := op.Responses.Value(code)
		if r == nil || r.Value == nil {
			continue
		}
		var bodies []string
		for _, media := range sortedKeys(r.Value.Content) {
			bodies = append(bodies, fmt.Sprintf("`%s` %s", media, typeOf(r.Value.Content[media].Schema, schemas)))
		}
		desc := ""
		if r.Value.Description != nil {
			desc = *r.Value.Description
		}
		fmt.Fprintf(b, "| %s | %s | %s |\n", code, Cell(desc), strings.Join(bodies, ", "))
	}
	b.WriteString("\n")
}

func curl(b *strings.Builder, o operation, body string) {
	fmt.Fprintf(b, "### Example call\n\n```sh\ncurl --fail-with-body -X %s \"https://aiyori.example.org%s%s\" \\\n"+
		"  -H \"Authorization: Bearer $AIYORI_API_KEY\"", o.Method, o.Base, o.Path)
	if body != "" {
		fmt.Fprintf(b, " \\\n  -H \"Content-Type: application/json\" \\\n  -d '%s'", strings.ReplaceAll(body, "'", `'\''`))
	}
	b.WriteString("\n```\n\n")
}

// tagPage is a tag's page, reference/api/<tag>.md: the scopes its
// operations need, a table of them and a section per operation. One page
// per tag, not per operation: the site's frame and sidebar are rendered
// into every page and outweighed an operation's few KB many times. The
// outline shows only the operations, not each one's parts.
func tagPage(tag *openapi3.Tag, ops []operation) string {
	var b strings.Builder
	fmt.Fprintf(&b, "---\noutline: 2\n---\n\n# %s\n\n%s\n\n", tag.Name, Prose(tag.Description))
	scopes := map[string]bool{}
	for _, o := range ops {
		for _, s := range api.Scopes(o.Method, o.Op) {
			scopes[s] = true
		}
	}
	b.WriteString("## Scopes\n\nAn API key needs one of these scopes for each operation, as [Build an agent](../../how-to/build-an-agent.md) explains: " +
		"`<tag>:read` for reading, `<tag>:write` for changing, `admin` for what only admins may do.\n\n")
	for _, s := range sortedKeys(scopes) {
		fmt.Fprintf(&b, "- `%s`\n", s)
	}
	b.WriteString("\n## Operations\n\n| Operation | Request | Scope | Summary |\n|---|---|---|---|\n")
	for _, o := range ops {
		fmt.Fprintf(&b, "| [%s](#%s) | `%s %s` | `%s` | %s |\n", o.Name, o.Name, o.Method, o.Path, o.Scope, Cell(o.Op.Summary))
	}
	b.WriteString("\n")
	for _, o := range ops {
		operationSection(&b, o)
		b.WriteString("\n")
	}
	return b.String()
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
