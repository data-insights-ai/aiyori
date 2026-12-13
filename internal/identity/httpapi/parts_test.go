// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity/httpapi"
)

// The public adapter holds no part that checks no caller by design, so no
// handler can mint a demo persona's key (visitors) or reach the accounts
// identity providers manage (provisioning): least privilege at the public
// boundary.
func TestPartsHoldNoCallerlessPart(t *testing.T) {
	callerless := []string{"github.com/data-insights-ai/aiyori/internal/identity/visitors", "github.com/data-insights-ai/aiyori/internal/identity/provisioning"}
	for f := range reflect.TypeFor[httpapi.Parts]().Fields() {
		if f.Type.Kind() == reflect.Pointer && slices.Contains(callerless, f.Type.Elem().PkgPath()) {
			t.Errorf("Parts.%s is %v, a part that checks no caller", f.Name, f.Type)
		}
	}
}
