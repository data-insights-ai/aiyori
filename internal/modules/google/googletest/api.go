// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package googletest

import (
	"net/http"

	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/googleapi"
)

// API is the module's own google.API on h, for another module's tests
// against a fake Google: Google's statuses read as the module's errors.
func API(h *http.Client) google.API { return googleapi.New(h) }
