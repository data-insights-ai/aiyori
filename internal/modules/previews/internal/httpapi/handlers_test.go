// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/previews/internal/httpapi"
)

// The module declares that it keeps no person's data, with its reason.
func TestThePreviewsKeepNoPersonsData(t *testing.T) {
	if httpapi.Personal.Keeps() || httpapi.Personal.None == "" {
		t.Errorf("personal %+v", httpapi.Personal)
	}
}
