// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/data-insights-ai/aiyori/internal/modules/gifs"
)

// Each error of the module has its status, and only a malformed field
// tells its text.
func TestTheErrorsMapToTheirStatus(t *testing.T) {
	for err, want := range map[error]int{
		gifs.ErrNotFound: http.StatusNotFound, gifs.ErrForbidden: http.StatusForbidden, gifs.ErrInvalidInput: http.StatusUnprocessableEntity,
		gifs.ErrBusy: http.StatusTooManyRequests, gifs.ErrUnavailable: http.StatusBadGateway,
	} {
		if got, ok := Status(fmt.Errorf("x: %w", err)); !ok || got != want {
			t.Errorf("%v: %d", err, got)
		}
	}
	if _, ok := Status(errors.New("other")); ok {
		t.Error("an error of another mapped")
	}
	if !Detail(gifs.ErrInvalidInput) || Detail(gifs.ErrUnavailable) {
		t.Error("detail")
	}
}

func TestAGifThatFailsPartWayAbortsTheResponse(t *testing.T) {
	cut := abortOnError{io.NopCloser(io.MultiReader(strings.NewReader("GIF89a"), iotest.ErrReader(errors.New("over the cap"))))}
	defer func() {
		if err, _ := recover().(error); !errors.Is(err, http.ErrAbortHandler) {
			t.Errorf("recovered %v, want http.ErrAbortHandler", err)
		}
	}()
	_, _ = io.ReadAll(cut)
	t.Error("a failed read ended normally")
}

func TestAWholeGifEndsNormally(t *testing.T) {
	got, err := io.ReadAll(abortOnError{io.NopCloser(strings.NewReader("GIF89a"))})
	if err != nil || string(got) != "GIF89a" {
		t.Errorf("%q, %v", got, err)
	}
}
