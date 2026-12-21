// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"fmt"
	"slices"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

// checkRuntimeScopes refuses an operation whose x-runtime-scopes names an
// area without a scope at its level, so no key could call it.
func (s *Scopes) checkRuntimeScopes() error {
	for id, r := range s.rules {
		if len(r.scopes) < 2 { // only x-runtime-scopes names scopes by hand
			continue
		}
		for _, scope := range r.scopes {
			if !slices.ContainsFunc(s.list, func(sc Scope) bool { return sc.Name == scope }) {
				return fmt.Errorf("operation %s: x-runtime-scopes names %q, no tag's scope", id, scope)
			}
		}
	}
	return nil
}

// runtimeAreas refuses an x-runtime-scopes that could lower what an
// operation needs unnoticed: anything but two or more area names, or one
// beside x-permission admin, whose admin scope it would drop.
func runtimeAreas(op *openapi3.Operation) error {
	ext, ok := op.Extensions["x-runtime-scopes"]
	if !ok {
		return nil
	}
	list, _ := ext.([]any)
	for _, v := range list {
		if name, isName := v.(string); !isName || name == "" || strings.Contains(name, ":") {
			list = nil
			break
		}
	}
	switch {
	case len(list) < 2:
		return fmt.Errorf("operation %s: x-runtime-scopes is %v; it lists two or more areas", op.OperationID, ext)
	case op.Extensions["x-permission"] == "admin":
		return fmt.Errorf("operation %s: x-runtime-scopes beside x-permission admin would drop its admin scope", op.OperationID)
	}
	return nil
}
