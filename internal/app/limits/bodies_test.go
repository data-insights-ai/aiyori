// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package limits

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/iotest"
)

// A body its connection cut off is the client's fault, 408 however a
// service wraps the read error; any other read error stays the server's.
func TestABodyCutOffIsTooSlow(t *testing.T) {
	for name, tc := range map[string]struct {
		cause error
		want  int
	}{
		"deadline":     {fmt.Errorf("read tcp: %w", os.ErrDeadlineExceeded), http.StatusRequestTimeout},
		"another read": {errors.New("disk on fire"), 0},
	} {
		t.Run(name, func(t *testing.T) {
			var got error
			handler := LimitBody(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				_, err := io.ReadAll(r.Body)
				got = fmt.Errorf("read the image: %w", err)
			}))
			body := io.MultiReader(strings.NewReader("some bytes"), iotest.ErrReader(tc.cause))
			handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/api/v1/me/avatar", body))
			if status, _ := Status(got); status != tc.want || !errors.Is(got, tc.cause) {
				t.Errorf("%v: status %d, want %d with the cause kept", got, status, tc.want)
			}
		})
	}
}
