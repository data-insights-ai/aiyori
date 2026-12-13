// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat/httpapi"
)

// The public adapter holds no part that checks no caller by design, so no
// handler can reach imports, records, relayed origins, observing or wake
// (least privilege at the public boundary).
func TestPartsHoldNoCallerlessPart(t *testing.T) {
	const parts = "github.com/data-insights-ai/aiyori/internal/chat/"
	callerless := []string{parts + "importing", parts + "records", parts + "relayed", parts + "observing", parts + "wake"}
	for f := range reflect.TypeFor[httpapi.Parts]().Fields() {
		if f.Type.Kind() == reflect.Pointer && slices.Contains(callerless, f.Type.Elem().PkgPath()) {
			t.Errorf("Parts.%s is %v, a part that checks no caller", f.Name, f.Type)
		}
	}
}
