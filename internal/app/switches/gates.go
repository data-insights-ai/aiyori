// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package switches

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// Operations are the operations of the modules' parts of the contract, by
// their generated names, each with its module. A part (api.CorePart's
// kind) embeds the generated interface of its fragment's operations, whose
// methods are those names, so the map follows the contract without a list
// to keep. A part of another shape is an error: its operations would
// escape their module's switch. A module that is always on has none.
func Operations(built []module.Built) (map[string]string, error) {
	out := map[string]string{}
	for _, b := range built {
		if b.API == nil || b.AlwaysOn {
			continue
		}
		t := reflect.TypeOf(b.API)
		if t.Kind() != reflect.Struct || t.NumField() != 1 || t.Field(0).Type.Kind() != reflect.Interface {
			return nil, fmt.Errorf("module %s: its API is a %s, not a part that embeds its operations' interface", b.Name, t)
		}
		ops := t.Field(0).Type
		for m := range ops.Methods() {
			out[m.Name] = b.Name
		}
	}
	return out, nil
}

// Middleware refuses an operation of a switched-off module with ErrOff
// before its handler runs; owners are Operations. Without set every module
// takes work (a test's routes). A request that started
// before the switch finishes: only new ones are refused.
func Middleware(set module.Switches, owners map[string]string) api.StrictMiddlewareFunc {
	return func(next api.StrictHandlerFunc, operationID string) api.StrictHandlerFunc {
		owner, ok := owners[operationID]
		if !ok || set == nil {
			return next
		}
		return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
			if !set.On(owner) {
				return nil, fmt.Errorf("%w: %s", ErrOff, owner)
			}
			return next(ctx, w, r, request)
		}
	}
}

// Endpoint refuses a request to the module's routes outside the contract
// (an incoming webhook, MCP, a meeting tool's event) while it is off, as
// problem answers an operation's error.
func Endpoint(set module.Switches, owner string, problem func(http.ResponseWriter, *http.Request, error)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if set != nil && !set.On(owner) {
				problem(w, r, fmt.Errorf("%w: %s", ErrOff, owner))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Open says whether an operation, by its contract id (searchGifs), takes
// calls now (module.Calls.Open); owners are Operations, by Go name.
func Open(set module.Switches, owners map[string]string) func(operation string) bool {
	return func(operation string) bool {
		if set == nil || operation == "" {
			return true
		}
		owner, ok := owners[strings.ToUpper(operation[:1])+operation[1:]]
		return !ok || set.On(owner)
	}
}
