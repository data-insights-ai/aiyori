// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/dictation"
)

// Each error of the module has its status, and only a malformed field or
// a refusal tells its text.
func TestTheErrorsMapToTheirStatus(t *testing.T) {
	for err, want := range map[error]int{
		dictation.ErrNotFound: http.StatusNotFound, dictation.ErrForbidden: http.StatusForbidden,
		dictation.ErrInvalidInput: http.StatusUnprocessableEntity, dictation.ErrTooMany: http.StatusTooManyRequests,
		dictation.ErrUnavailable: http.StatusBadGateway,
	} {
		if got, ok := Status(fmt.Errorf("x: %w", err)); !ok || got != want {
			t.Errorf("%v: %d", err, got)
		}
	}
	if _, ok := Status(errors.New("other")); ok {
		t.Error("an error of another mapped")
	}
	if !Detail(dictation.ErrInvalidInput) || Detail(dictation.ErrUnavailable) {
		t.Error("detail")
	}
}
