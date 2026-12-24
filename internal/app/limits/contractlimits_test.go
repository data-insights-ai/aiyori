// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package limits

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// A request is a tree: "path", "query" and "header" hold the parameters by
// name, "body" the JSON body. A limit case changes one value in a copy.
type tree = map[string]any

// limitCase is one limit of the contract: a value at it, which passes, and
// one past it, which is refused.
type limitCase struct {
	where, rule string
	path        []any
	at, past    any
}

// patterns are a value that matches each pattern of the contract and one
// that does not.
var patterns = map[string][2]string{
	`^[A-Za-z0-9_.-]{1,128}$`:                 {"google_calendar_list_events", "a tool"},
	"^[0-9]{4}-(0[1-9]|1[0-2])$":              {"2026-11", "2026-13"},
	"^([01][0-9]|2[0-3]):[0-5][0-9]$":         {"23:59", "24:00"},
	"^(([01][0-9]|2[0-3]):[0-5][0-9]|24:00)$": {"24:00", "24:01"},
	"^[a-z][a-z0-9-]{0,31}$":                  {"a" + strings.Repeat("b", 31), "a" + strings.Repeat("b", 32)},
	"^[a-z0-9]+(-[a-z0-9]+)*$":                {"a-" + strings.Repeat("b", 30), "a--b"},
	"^[A-Za-z0-9_-]{1,64}$":                   {strings.Repeat("a", 64), strings.Repeat("a", 65)},
	"^[A-Za-z0-9]{1,64}$":                     {strings.Repeat("a", 64), "a_b"},
	"^[A-Za-z0-9_-]{1,200}$":                  {strings.Repeat("a", 200), strings.Repeat("a", 201)},
	"^[A-Za-z0-9_-]{1,1000}$":                 {strings.Repeat("a", 1000), strings.Repeat("a", 1001)},
	"^[A-Za-z0-9_-]+$":                        {"aB0_-", "a b"},
	"^[A-Za-z0-9_.:-]{1,64}$":                 {"a.b:c-" + strings.Repeat("d", 58), "a b"},
	"^[A-Za-z0-9+/=_-]+$":                     {"aB0+/=_-", "a b"},
	"^[0-9a-f]{64}$":                          {strings.Repeat("0", 64), strings.Repeat("0", 63) + "g"},
	"^[a-z]{2}$":                              {"en", "eng"},
	"^[!-~]{1,255}$":                          {strings.Repeat("a", 255), strings.Repeat("a", 256)},
}

// Every limit of every request in the contract is enforced, and a value at
// the limit passes: the validator neither misses a limit nor refuses what
// the contract allows. Its answer names the field and the rule, never the
// value sent.
func TestEveryLimitOfTheContractIsEnforced(t *testing.T) {
	t.Parallel()
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	h := mustLimits(t, spec)
	checked := 0
	for path, item := range spec.Paths.Map() {
		for method, op := range item.Operations() {
			base, cases := requestOf(item, op)
			if rec := send(h, method, path, op, base); rec.Code != http.StatusNoContent {
				t.Errorf("%s: a valid request: %d %s", op.OperationID, rec.Code, rec.Body)
			}
			for _, c := range cases {
				checked++
				checkLimit(t, h, method, path, op, base, c)
			}
		}
	}
	if checked < 150 {
		t.Errorf("checked %d limits; the contract has more", checked)
	}
}

func checkLimit(t *testing.T, h http.Handler, method, path string, op *openapi3.Operation, base tree, c limitCase) {
	t.Helper()
	at, past := clone(base).(tree), clone(base).(tree)
	set(at, c.path, c.at)
	set(past, c.path, c.past)
	if rec := send(h, method, path, op, at); rec.Code != http.StatusNoContent {
		t.Errorf("%s %s at %s: %d %s", op.OperationID, c.where, c.rule, rec.Code, rec.Body)
	}
	rec := send(h, method, path, op, past)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("%s %s past %s: %d, want 400", op.OperationID, c.where, c.rule, rec.Code)
		return
	}
	if s, ok := c.past.(string); ok && len(s) > 3 && strings.Contains(rec.Body.String(), s) {
		t.Errorf("%s %s: the answer echoes the value: %s", op.OperationID, c.where, rec.Body)
	}
}

// verdictHandler answers what Verdict would: the Refusal, else 204.
func verdictHandler() http.Handler {
	verdict := Verdict()(func(_ context.Context, w http.ResponseWriter, _ *http.Request, _ any) (any, error) {
		w.WriteHeader(http.StatusNoContent)
		return nil, nil //nolint:nilnil // nothing to answer
	}, "")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := verdict(r.Context(), w, r, nil); err != nil {
			api.WriteProblem(w, api.ProblemInvalidRequest, err.Error())
		}
	})
}

// requestOf is a valid request for op, with every parameter and property
// set, and the limits it can break.
func requestOf(item *openapi3.PathItem, op *openapi3.Operation) (tree, []limitCase) {
	req := tree{"path": tree{}, "query": tree{}, "header": tree{}}
	var cases []limitCase
	add := func(c limitCase) { cases = append(cases, c) }
	for _, ref := range append(append(openapi3.Parameters{}, item.Parameters...), op.Parameters...) {
		p := ref.Value
		req[p.In].(tree)[p.Name] = valueOf(p.Schema.Value, 0)
		if p.In == openapi3.ParameterInPath {
			// An empty path segment matches no route; the API's router
			// answers it 404, and no path parameter has another limit.
			continue
		}
		limitsOf(p.Schema.Value, []any{p.In, p.Name}, add)
	}
	if body := jsonBody(op); body != nil {
		req["body"] = valueOf(body, 0)
		limitsOf(body, []any{"body"}, add)
	}
	return req, cases
}

func jsonBody(op *openapi3.Operation) *openapi3.Schema {
	if op.RequestBody == nil {
		return nil
	}
	if mt := op.RequestBody.Value.Content.Get("application/json"); mt != nil {
		return mt.Schema.Value
	}
	return nil
}

// limitsOf adds the limits of s and of what it holds, found at path.
func limitsOf(s *openapi3.Schema, path []any, add func(limitCase)) {
	where := fmt.Sprint(path[1:]...)
	limit := func(rule string, at, past any) {
		add(limitCase{where: where, rule: rule, path: path, at: at, past: past})
	}
	if s.MaxLength != nil {
		n := int(*s.MaxLength)
		limit(fmt.Sprint("maxLength ", n), sized(s, n), sized(s, n+1))
	}
	if s.MinLength > 0 {
		n := int(s.MinLength)
		limit(fmt.Sprint("minLength ", n), sized(s, n), sized(s, n-1))
	}
	if s.MaxItems != nil {
		n := int(*s.MaxItems)
		limit(fmt.Sprint("maxItems ", n), itemsOf(s, n), itemsOf(s, n+1))
	}
	if s.MinItems > 0 {
		n := int(s.MinItems)
		limit(fmt.Sprint("minItems ", n), itemsOf(s, n), itemsOf(s, n-1))
	}
	if s.Max != nil {
		limit(fmt.Sprint("maximum ", *s.Max), numberOf(s, *s.Max), numberOf(s, *s.Max+1))
	}
	if s.Min != nil {
		limit(fmt.Sprint("minimum ", *s.Min), numberOf(s, *s.Min), numberOf(s, *s.Min-1))
	}
	if s.Pattern != "" {
		limit("pattern", patterns[s.Pattern][0], patterns[s.Pattern][1])
	}
	if s.MinProps > 0 {
		limit("minProperties", valueOf(s, 0), tree{})
	}
	for name, prop := range s.Properties {
		limitsOf(prop.Value, append(append([]any{}, path...), name), add)
	}
	if s.Items != nil {
		limitsOf(s.Items.Value, append(append([]any{}, path...), 0), add)
	}
}

// valueOf is a valid value of s, the i-th of several where they must differ.
func valueOf(s *openapi3.Schema, i int) any {
	switch {
	case len(s.Enum) > 0:
		return s.Enum[i%len(s.Enum)]
	case s.Type.Is("object"):
		v := tree{}
		for name, prop := range s.Properties {
			v[name] = valueOf(prop.Value, i)
		}
		return v
	case s.Type.Is("array"):
		return itemsOf(s, max(int(s.MinItems), 1))
	case s.Type.Is("integer"), s.Type.Is("number"):
		return numberOf(s, low(s))
	case s.Type.Is("boolean"):
		return true
	}
	return stringOf(s, i)
}

func low(s *openapi3.Schema) float64 {
	switch {
	case s.Min != nil:
		return *s.Min
	case s.Max != nil && *s.Max < 1:
		return *s.Max
	}
	return 1
}

func numberOf(s *openapi3.Schema, n float64) any {
	if s.Type.Is("integer") {
		return int64(n)
	}
	return n
}

func itemsOf(s *openapi3.Schema, n int) []any {
	items := make([]any, n)
	for i := range items {
		items[i] = valueOf(s.Items.Value, i)
	}
	return items
}

// stringOf is a valid string of s, distinct for each i.
func stringOf(s *openapi3.Schema, i int) string {
	if p, ok := patterns[s.Pattern]; ok {
		return p[0]
	}
	switch s.Format {
	case "uuid":
		return fmt.Sprintf("0193a5d0-0000-7000-8000-%012d", i)
	case "date-time":
		return "2026-11-27T10:00:00Z"
	}
	n := max(int(s.MinLength), 4)
	if s.MaxLength != nil {
		n = min(n, int(*s.MaxLength))
	}
	return sized(s, n, i)
}

// sized is a string of s with n characters, the i-th where they must differ.
func sized(s *openapi3.Schema, n int, i ...int) string {
	tag := ""
	if len(i) > 0 {
		tag = strconv.Itoa(i[0])
	}
	fill := func(prefix, suffix string) string {
		return prefix + strings.Repeat("a", max(n-len(prefix)-len(suffix)-len(tag), 0)) + tag + suffix
	}
	switch s.Format {
	case "email":
		return fill("", "@example.com")
	case "uri", "uri-reference":
		return fill("https://example.com/", "")
	}
	return fill("", "")
}

// send calls h with the request req describes.
func send(h http.Handler, method, path string, op *openapi3.Operation, req tree) *httptest.ResponseRecorder {
	for name, v := range req["path"].(tree) {
		path = strings.ReplaceAll(path, "{"+name+"}", url.PathEscape(param(v)))
	}
	query := url.Values{}
	for name, v := range req["query"].(tree) {
		if list, ok := v.([]any); ok {
			for _, item := range list {
				query.Add(name, param(item))
			}
			continue
		}
		query.Set(name, param(v))
	}
	var body bytes.Buffer
	if jsonBody(op) != nil {
		_ = json.MarshalWrite(&body, req["body"])
	}
	r := httptest.NewRequestWithContext(context.Background(), method, "/api/v1"+path+"?"+query.Encode(), &body)
	r.Header.Set("Content-Type", "application/json")
	for name, v := range req["header"].(tree) {
		r.Header.Set(name, param(v))
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func param(v any) string {
	if f, ok := v.(float64); ok {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

func clone(v any) any {
	switch v := v.(type) {
	case tree:
		c := tree{}
		for k, item := range v {
			c[k] = clone(item)
		}
		return c
	case []any:
		c := make([]any, len(v))
		for i, item := range v {
			c[i] = clone(item)
		}
		return c
	}
	return v
}

// set puts v at path in t.
func set(t tree, path []any, v any) {
	var at any = t
	for _, key := range path[:len(path)-1] {
		switch k := key.(type) {
		case string:
			at = at.(tree)[k]
		case int:
			at = at.([]any)[k]
		}
	}
	switch k := path[len(path)-1].(type) {
	case string:
		at.(tree)[k] = v
	case int:
		at.([]any)[k] = v
	}
}

// The routes are matched by a ServeMux built at start: a request costs a
// match and the check, a small part of building the routes again.
func TestTheContractIsReadOnceAtStart(t *testing.T) {
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	build := testing.AllocsPerRun(1, func() { mustLimits(t, spec) })
	h := mustLimits(t, spec)
	request := testing.AllocsPerRun(100, func() {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/channels?limit=50", nil)
		h.ServeHTTP(httptest.NewRecorder(), r)
	})
	if request*10 > build {
		t.Errorf("%.0f allocations per request against %.0f to build the routes: they are built again", request, build)
	}
}

func mustLimits(tb testing.TB, spec *openapi3.T) http.Handler {
	tb.Helper()
	h, err := Contract(spec, verdictHandler())
	if err != nil {
		tb.Fatal(err)
	}
	return h
}

func BenchmarkContractLimits(b *testing.B) {
	spec, err := api.GetSpec()
	if err != nil {
		b.Fatal(err)
	}
	h := mustLimits(b, spec)
	body := `{"markdown":"` + strings.Repeat("a", 2000) + `"}`
	for b.Loop() {
		r := httptest.NewRequestWithContext(b.Context(), http.MethodPost, "/api/v1/channels/0193a5d0-0000-7000-8000-000000000001/messages", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
}

// A JSON type without a body is no body where the body is optional: an
// API client may name the type on every request.
func TestAnOptionalBodyMayBeLeftOut(t *testing.T) {
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	h := mustLimits(t, spec)
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/login/options", http.NoBody)
	r.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if rec.Code != http.StatusNoContent {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}
