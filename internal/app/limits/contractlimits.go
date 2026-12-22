// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package limits

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// Contract checks a request against what api/openapi.yaml says of it
// (lengths, counts, ranges, patterns, required and unknown fields), so a
// limit in the contract is a limit of the API and no service needs to repeat
// it (ADR 0003). It checks before the API's router, while the body can still
// be read, and leaves the verdict to Verdict, which answers it after
// the caller and their scopes are checked: a refused key learns nothing of
// the contract's rules. The routes are matched by a ServeMux built once
// here, as the API's own router matches them. Octet-stream bodies (uploads,
// the avatar, the logo) are left to limitBody and their service: they are
// not JSON, and reading them here would hold the whole upload.
//
// The schemas are checked with kin-openapi's OpenAPI 3.0 validator: for a
// 3.1 document it compiles a JSON Schema 2020 validator on every request,
// which costs ten times the check. The requests use no keyword of 3.1
// alone, and a schema that starts to fails the start (requestKeywords).
func Contract(spec *openapi3.T, next http.Handler) (http.Handler, error) {
	checked := *spec
	checked.OpenAPI = "3.0.3"
	mux := http.NewServeMux()
	mux.Handle("/", next) // what the contract does not name, the API's router answers
	for path, item := range spec.Paths.Map() {
		for method, op := range item.Operations() {
			if err := RequestKeywords(op); err != nil {
				return nil, fmt.Errorf("%s: %w", op.OperationID, err)
			}
			mux.HandleFunc(method+" /api/v1"+path, Check(&checked, path, item, method, op, next))
		}
	}
	return mux, nil
}

// Check checks a request of op, then hands it to next.
func Check(spec *openapi3.T, path string, item *openapi3.PathItem, method string, op *openapi3.Operation, next http.Handler) http.HandlerFunc {
	names := pathNames(path)
	// identityhttp.Authenticate checks the credentials; the filter's own
	// check of them would read an upload's body.
	unsecured := *op
	unsecured.Security = &openapi3.SecurityRequirements{}
	route := &routers.Route{Spec: spec, Path: path, PathItem: item, Method: method, Operation: &unsecured}
	options := &openapi3filter.Options{
		SkipSettingDefaults: true, // the handlers apply defaults
		ExcludeRequestBody:  op.RequestBody != nil && op.RequestBody.Value.Content.Get("application/json") == nil,
	}
	anyType := op.OperationID == jsonWhateverItsType
	// A client may name a type and send no body; where the body is optional
	// that is no body, and the filter skips a body only when no type is named.
	optional := op.RequestBody != nil && !op.RequestBody.Value.Required
	return func(w http.ResponseWriter, r *http.Request) {
		params := make(map[string]string, len(names))
		for _, name := range names {
			params[name] = r.PathValue(name)
		}
		checked := r
		switch {
		case optional && r.ContentLength == 0:
			checked = r.Clone(r.Context())
			checked.Header.Del("Content-Type")
		case anyType:
			checked = r.Clone(r.Context())
			checked.Header.Set("Content-Type", "application/json")
		}
		err := openapi3filter.ValidateRequest(r.Context(), &openapi3filter.RequestValidationInput{
			Request: checked, PathParams: params, Route: route, Options: options,
		})
		// The check read the body and put a copy in its place.
		r.Body, r.GetBody, r.ContentLength = checked.Body, checked.GetBody, checked.ContentLength
		if err != nil {
			r = r.WithContext(context.WithValue(r.Context(), refusedKey{}, Refusal(err)))
		}
		next.ServeHTTP(w, r)
	}
}

// jsonWhateverItsType is the incoming webhook: senders post JSON without
// saying so (curl -d sends it as a form), and its handler reads the body as
// JSON whatever the type, so it is checked as JSON whatever the type too.
const jsonWhateverItsType = "PostWebhookMessage"

var errOnly31 = errors.New("a request schema uses a keyword the OpenAPI 3.0 validator does not check")

// RequestKeywords refuses a request schema of op with a keyword of OpenAPI
// 3.1 alone, which Contract would not check.
func RequestKeywords(op *openapi3.Operation) error {
	var schemas []*openapi3.SchemaRef
	for _, p := range op.Parameters {
		schemas = append(schemas, p.Value.Schema)
	}
	if op.RequestBody != nil {
		for _, mt := range op.RequestBody.Value.Content {
			schemas = append(schemas, mt.Schema)
		}
	}
	for _, ref := range schemas {
		err := ref.WalkSubtree(func(_ string, ref *openapi3.SchemaRef) error {
			if only31(ref.Value) {
				return errOnly31
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func only31(s *openapi3.Schema) bool {
	return slices.Contains([]bool{
		s.Const != nil, len(s.PrefixItems) != 0, s.Contains != nil, len(s.PatternProperties) != 0,
		len(s.DependentSchemas) != 0, s.PropertyNames != nil, s.If != nil, s.Then != nil, s.Else != nil,
		len(s.DependentRequired) != 0, len(s.Defs) != 0, s.ContentSchema != nil,
		s.UnevaluatedItems.Has != nil, s.UnevaluatedItems.Schema != nil,
		s.UnevaluatedProperties.Has != nil, s.UnevaluatedProperties.Schema != nil,
		s.Type != nil && len(*s.Type) > 1,
	}, true)
}

var pathName = regexp.MustCompile(`\{([^}]+)\}`)

// pathNames are the parameter names in a contract path.
func pathNames(path string) []string {
	var names []string
	for _, m := range pathName.FindAllStringSubmatch(path, -1) {
		names = append(names, m[1])
	}
	return names
}

type refusedKey struct{}

// Refused is the contract's refusal of a request that Check let through
// to a handler that answers it itself.
func Refused(ctx context.Context) (error, bool) {
	err, ok := ctx.Value(refusedKey{}).(error)
	return err, ok
}

// ErrContract is a request that breaks the contract; its text names the
// field and the rule it breaks, never the value it was sent.
var ErrContract = errors.New("the request breaks the contract")

// errTooLarge is a body over limitBody's size, met while checking it.
var errTooLarge = errors.New("request body too large")

// Refusal is the error of a request the contract's check refused: a body
// over its size stays recognizable as too large, any other refusal is an
// ErrContract naming the field and rule, never the value sent.
func Refusal(err error) error {
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return errTooLarge
	}
	return fmt.Errorf("%w: %s", ErrContract, limitDetail(err))
}

// Verdict answers what Contract refused, once the strict
// handler's other middlewares let the caller through.
func Verdict() api.StrictMiddlewareFunc {
	return func(f api.StrictHandlerFunc, _ string) api.StrictHandlerFunc {
		return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
			if err, ok := ctx.Value(refusedKey{}).(error); ok {
				return nil, err
			}
			return f(ctx, w, r, request)
		}
	}
}

// Status is the status of a Refusal of Contract and of a body cut off for
// slowness.
func Status(err error) (int, bool) {
	switch {
	case errors.Is(err, ErrContract):
		return http.StatusBadRequest, true
	case errors.Is(err, errTooLarge):
		return http.StatusRequestEntityTooLarge, true
	case errors.Is(err, ErrTooSlow):
		return http.StatusRequestTimeout, true
	}
	return 0, false
}

// Detail reports that a Refusal of Contract may name the field and the rule
// it broke to the client.
func Detail(err error) bool { return errors.Is(err, ErrContract) }

// limitDetail is "<field>: <rule>", such as "markdown: maxLength 40000".
func limitDetail(err error) string {
	field := "body"
	if re, ok := errors.AsType[*openapi3filter.RequestError](err); ok && re.Parameter != nil {
		field = re.Parameter.Name
	}
	se, ok := errors.AsType[*openapi3.SchemaError](err)
	if !ok {
		if errors.Is(err, openapi3filter.ErrInvalidRequired) {
			return field + ": required"
		}
		return field + ": not as the contract describes it"
	}
	if pointer := se.JSONPointer(); len(pointer) > 0 && field == "body" {
		field = strings.Join(pointer, ".")
	}
	if se.SchemaField == "required" {
		return field + ": " + se.Reason // the missing property, named by the contract
	}
	return field + ": " + rule(se)
}

// rule is the schema keyword a value broke and, for a limit, the limit.
func rule(se *openapi3.SchemaError) string {
	s := se.Schema
	limits := map[string]string{
		"maxLength": maxCount(s.MaxLength), "minLength": fmt.Sprint(s.MinLength),
		"maxItems": maxCount(s.MaxItems), "minItems": fmt.Sprint(s.MinItems),
		"maximum": number(s.Max), "minimum": number(s.Min),
	}
	if limit, ok := limits[se.SchemaField]; ok && limit != "" {
		return se.SchemaField + " " + limit
	}
	return se.SchemaField
}

func maxCount(n *uint64) string {
	if n == nil {
		return ""
	}
	return fmt.Sprint(*n)
}

func number(n *float64) string {
	if n == nil {
		return ""
	}
	return fmt.Sprint(*n)
}
