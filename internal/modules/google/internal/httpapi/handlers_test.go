// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/httpapi"
)

// Each of the module's errors has its status, wrapped or not; only those
// that name a field, a clash or Google's failure show their text.
func TestTheModulesErrorsMapToTheirStatus(t *testing.T) {
	for err, want := range map[error]int{
		google.ErrNotFound: http.StatusNotFound, google.ErrForbidden: http.StatusForbidden,
		google.ErrInvalidInput: http.StatusUnprocessableEntity, google.ErrConflict: http.StatusConflict,
		google.ErrUnavailable: http.StatusBadGateway,
	} {
		if got, ok := httpapi.Status(fmt.Errorf("wrapped: %w", err)); !ok || got != want {
			t.Errorf("%v: %d, want %d", err, got, want)
		}
	}
	if _, ok := httpapi.Status(errors.New("other")); ok {
		t.Error("another error has a status")
	}
	if httpapi.Detail(google.ErrForbidden) || !httpapi.Detail(google.ErrInvalidInput) {
		t.Error("detail")
	}
}
