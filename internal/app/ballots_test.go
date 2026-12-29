// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/unrecorded"
)

// A ballot reaches the service without a session and says nothing but the
// poll and the ballot: a field more, a cookie or a key is refused, and an
// unknown poll answers as a token that does not verify.
func TestAnAnonymousBallotCarriesNothingElse(t *testing.T) {
	t.Parallel()
	w := newContractWorld(t)
	fill := func(n int) string { return strings.Repeat("A", n) }
	ballot := `"ballot":{"key":"` + fill(43) + `=","randomizer":"` + fill(43) + `=","token":"` + fill(512) + `","revision":1,"nonce":"` + fill(16) +
		`","ciphertext":"` + fill(363) + `=","signature":"` + fill(86) + `=="}`
	body := `{"pollId":"` + uuid.NewV7().String() + `",` + ballot + `}`
	for name, c := range map[string]struct {
		body   string
		header [2]string
		want   int
	}{
		"unknown poll":     {body: body, want: http.StatusUnprocessableEntity},
		"with who sent it": {body: strings.Replace(body, "{", `{"userId":"`+uuid.NewV7().String()+`",`, 1), want: http.StatusBadRequest},
		"with a cookie":    {body: body, header: [2]string{"Cookie", "a=b"}, want: http.StatusUnprocessableEntity},
		"with a key":       {body: body, header: [2]string{"Authorization", "Bearer " + w.key(t, "chat:write")}, want: http.StatusUnprocessableEntity},
	} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, unrecorded.Path, strings.NewReader(c.body))
		r.Header.Set("Content-Type", "application/json")
		if c.header[0] != "" {
			r.Header.Set(c.header[0], c.header[1])
		}
		rec := httptest.NewRecorder()
		w.app.handler.ServeHTTP(rec, r)
		if rec.Code != c.want {
			t.Errorf("%s: %d %s, want %d", name, rec.Code, rec.Body, c.want)
		}
	}
}
