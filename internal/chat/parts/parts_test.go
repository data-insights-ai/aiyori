// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package parts_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat/parts"
)

// Parts names services of chat's parts only, each one by pointer.
func TestPartsNameOnlyTheServicesOfTheParts(t *testing.T) {
	typ := reflect.TypeFor[parts.Parts]()
	for f := range typ.Fields() {
		s := f.Type
		if s.Kind() != reflect.Pointer || s.Elem().Name() != "Service" ||
			!strings.HasPrefix(s.Elem().PkgPath(), "github.com/data-insights-ai/aiyori/internal/chat/") {
			t.Errorf("%s is %v, not a part's *Service", f.Name, s)
		}
	}
}
