// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"slices"
	"testing"
)

// An operation's x-also-scopes is a list of scope names or a contract
// error: a scope its service checks on top is never dropped unnoticed.
func TestXAlsoScopesIsAListOfNames(t *testing.T) {
	got, err := scopeNames("op", "x-also-scopes", []any{"assistant-confirmation:write"})
	if err != nil || !slices.Equal(got, []string{"assistant-confirmation:write"}) {
		t.Errorf("a list: %v, %v", got, err)
	}
	if got, err := scopeNames("op", "x-also-scopes", nil); err != nil || got != nil {
		t.Errorf("none: %v, %v", got, err)
	}
	for _, bad := range []any{"assistant-confirmation:write", []any{1}, []any{}, []any{""}, map[string]any{}} {
		if _, err := scopeNames("op", "x-also-scopes", bad); err == nil {
			t.Errorf("%#v passed", bad)
		}
	}
}
