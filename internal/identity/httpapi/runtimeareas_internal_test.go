// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

// An x-runtime-scopes that would lower an operation's scope unnoticed is
// refused when the scopes load: one area, an entry that is no area name,
// or one beside x-permission admin.
func TestRuntimeScopesNameTwoAreasAndNoAdmin(t *testing.T) {
	for name, c := range map[string]struct {
		ext   map[string]any
		valid bool
	}{
		"none":              {map[string]any{}, true},
		"two areas":         {map[string]any{"x-runtime-scopes": []any{"assistant", "identity"}}, true},
		"one area":          {map[string]any{"x-runtime-scopes": []any{"assistant"}}, false},
		"a number":          {map[string]any{"x-runtime-scopes": []any{"assistant", 1}}, false},
		"a scope":           {map[string]any{"x-runtime-scopes": []any{"assistant:read", "identity"}}, false},
		"beside admin-only": {map[string]any{"x-runtime-scopes": []any{"assistant", "identity"}, "x-permission": "admin"}, false},
	} {
		err := runtimeAreas(&openapi3.Operation{OperationID: "op", Extensions: c.ext})
		if (err == nil) != c.valid {
			t.Errorf("%s: %v", name, err)
		}
	}
}
