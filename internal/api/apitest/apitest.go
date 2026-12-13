// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package apitest checks in handler tests that the API answers what its
// contract says: every answer of an operation, its status, headers and
// body, against api/openapi.yaml.
package apitest

import (
	"bytes"
	"io"
	"maps"
	"mime"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// operation is one operation of the contract and its route.
type operation struct {
	route *routers.Route
	// streams: an answer that is no JSON (a download, a stream of events)
	// goes to the client as it is written, unchecked.
	streams bool
}

type contract struct {
	mux *http.ServeMux
	ops map[string]operation
	// byName are the operations by their Go name, as in the strict
	// server's Visit<Name>Response.
	byName map[string]operation
}

var load = sync.OnceValues(func() (*contract, error) {
	spec, err := api.SignedSpec()
	if err != nil {
		return nil, err
	}
	checked := *spec
	checked.OpenAPI = "3.0.3" // as limits.Contract checks
	c := &contract{mux: http.NewServeMux(), ops: map[string]operation{}, byName: map[string]operation{}}
	for path, item := range spec.Paths.Map() {
		for method, op := range item.Operations() {
			pattern := method + " " + api.BasePath + path
			c.mux.Handle(pattern, http.NotFoundHandler())
			c.ops[pattern] = operation{
				route:   &routers.Route{Spec: &checked, Path: path, PathItem: item, Method: method, Operation: op},
				streams: op.Extensions["x-stream"] != nil || !answersJSON(op),
			}
			c.byName[goName(op.OperationID)] = c.ops[pattern]
		}
	}
	return c, nil
})

// answersJSON reports whether every answer of op is JSON or none.
func answersJSON(op *openapi3.Operation) bool {
	for _, r := range op.Responses.Map() {
		if r.Value == nil {
			continue
		}
		for media := range r.Value.Content {
			if !json(media) {
				return false
			}
		}
	}
	return true
}

func json(media string) bool {
	t, _, err := mime.ParseMediaType(media)
	return err == nil && (t == "application/json" || strings.HasSuffix(t, "+json"))
}

// Validated is h, each answer of which to an operation of the contract
// fails t unless the contract allows it: a status the operation lists (or
// its default), the headers and the body of that answer. Paths are under
// api.BasePath, or under prefix when the handler serves them without it
// (a module's handlers in a test, at "/").
func Validated(t testing.TB, h http.Handler, prefix string) http.Handler {
	t.Helper()
	c, err := load()
	if err != nil {
		t.Fatal(err)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lookup := r.Clone(r.Context())
		lookup.URL.Path = api.BasePath + strings.TrimPrefix(r.URL.Path, prefix)
		_, pattern := c.mux.Handler(lookup)
		op, ok := c.ops[pattern]
		if !ok || op.streams {
			h.ServeHTTP(w, r)
			return
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		res := rec.Result()
		body := rec.Body.Bytes()
		if err := check(r, op, res, body); err != nil {
			t.Errorf("%s %s answers %d against the contract: %v\n%s", r.Method, r.URL.Path, res.StatusCode, err, body)
		}
		maps.Copy(w.Header(), res.Header)
		w.WriteHeader(res.StatusCode)
		_, _ = w.Write(body)
	})
}

func check(r *http.Request, op operation, res *http.Response, body []byte) error {
	return openapi3filter.ValidateResponse(r.Context(), &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{Request: r, Route: op.route},
		Status:                 res.StatusCode,
		Header:                 res.Header,
		Body:                   io.NopCloser(bytes.NewReader(body)),
		Options: &openapi3filter.Options{
			IncludeResponseStatus: true,
			ExcludeResponseBody:   len(body) == 0,
			MultiError:            true,
		},
	})
}

// Error answers err as the api's problem writer does: a problem of the
// general type of status, err's text as its detail.
func Error(w http.ResponseWriter, err error, status int) {
	api.WriteProblem(w, api.StatusProblem(status), err.Error())
}

// RequestError answers a request the generated code could not decode, as
// the api does: 400 invalid-request.
func RequestError(w http.ResponseWriter, _ *http.Request, err error) {
	api.WriteProblem(w, api.ProblemInvalidRequest, err.Error())
}

// Routes serves the operations of si under api.BasePath as the api does
// (RequestError for a request it cannot decode), each answer checked
// (Validated).
func Routes(t testing.TB, si api.ServerInterface) http.Handler {
	t.Helper()
	return Validated(t, api.HandlerWithOptions(si, api.StdHTTPServerOptions{
		BaseURL: api.BasePath, BaseRouter: http.NewServeMux(), ErrorHandlerFunc: RequestError,
	}), api.BasePath)
}

// goName is an operationId as the generated code names it.
func goName(operationID string) string {
	return strings.ToUpper(operationID[:1]) + operationID[1:]
}

// Answer fails t unless the answer a strict handler returned (an
// api.<Operation><Status>...Response) is what the contract allows, as
// Validated checks it on the wire: it is written by its own Visit method,
// as the api writes it. A nil answer (the handler failed) is not checked.
func Answer(t testing.TB, answer any) {
	t.Helper()
	if answer == nil {
		return
	}
	c, err := load()
	if err != nil {
		t.Fatal(err)
	}
	v := reflect.ValueOf(answer)
	for i := range v.NumMethod() {
		name := v.Type().Method(i).Name
		op, ok := c.byName[strings.TrimSuffix(strings.TrimPrefix(name, "Visit"), "Response")]
		if !ok || !strings.HasPrefix(name, "Visit") {
			continue
		}
		if op.streams {
			return
		}
		rec := httptest.NewRecorder()
		if out := v.Method(i).Call([]reflect.Value{reflect.ValueOf(rec)}); !out[0].IsNil() {
			t.Fatalf("%T: %v", answer, out[0].Interface())
		}
		r := httptest.NewRequestWithContext(t.Context(), op.route.Method, api.BasePath, nil)
		if err := check(r, op, rec.Result(), rec.Body.Bytes()); err != nil {
			t.Errorf("%T answers %d against the contract: %v\n%s", answer, rec.Code, err, rec.Body.Bytes())
		}
		return
	}
	t.Errorf("%T answers no operation of the contract", answer)
}
