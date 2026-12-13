// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package apitest_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
)

// recorded is a test that records its failures instead of failing.
type recorded struct {
	testing.TB
	errors []string
}

func (r *recorded) Errorf(format string, args ...any) {
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
}

func (r *recorded) Helper() {}

func answer(status int, contentType, body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	})
}

// An answer the contract does not allow fails the test, at either prefix;
// one it allows, a problem among them, passes on unchanged.
func TestAnswersAreCheckedAgainstTheContract(t *testing.T) {
	for _, c := range []struct {
		name, prefix, path string
		h                  http.Handler
		fails              bool
	}{
		{"a list without items", api.BasePath, "/api/v1/emoji", answer(http.StatusOK, "application/json", `{"canAdd":true}`), true},
		{"the same at its module's root", "", "/emoji", answer(http.StatusOK, "application/json", `{"canAdd":true}`), true},
		{"a list", api.BasePath, "/api/v1/emoji", answer(http.StatusOK, "application/json", `{"items":[],"canAdd":true}`), false},
		{"text for an error", api.BasePath, "/api/v1/emoji", answer(http.StatusNotFound, "text/plain", "gone"), true},
		{"a problem", api.BasePath, "/api/v1/emoji", answer(http.StatusNotFound, "application/problem+json", `{"type":"about:blank","title":"x","status":404}`),
			false},
		{"no operation", api.BasePath, "/api/v1/nothing-here", answer(http.StatusOK, "text/plain", "x"), false},
	} {
		rec := &recorded{TB: t}
		res := httptest.NewRecorder()
		apitest.Validated(rec, c.h, c.prefix).ServeHTTP(res, httptest.NewRequestWithContext(t.Context(), http.MethodGet, c.path, nil))
		if fails := len(rec.errors) > 0; fails != c.fails || res.Body.Len() == 0 {
			t.Errorf("%s: failed %v (%v), answered %q", c.name, fails, rec.errors, res.Body)
		}
	}
}

// A strict handler's answer is checked as its Visit method writes it: a
// list whose items are nil is null on the wire, which the contract refuses.
func TestAStrictAnswerIsCheckedAsItIsWritten(t *testing.T) {
	for name, c := range map[string]struct {
		answer any
		fails  bool
	}{
		"a list":             {api.ListGroups200JSONResponse{Items: []api.Group{}}, false},
		"a list of null":     {api.ListGroups200JSONResponse{}, true},
		"no answer":          {nil, false},
		"not an operation's": {struct{}{}, true},
	} {
		rec := &recorded{TB: t}
		apitest.Answer(rec, c.answer)
		if fails := len(rec.errors) > 0; fails != c.fails {
			t.Errorf("%s: failed %v (%v)", name, fails, rec.errors)
		}
	}
}
