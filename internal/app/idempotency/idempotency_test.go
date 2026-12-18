// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package idempotency_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"uuid"

	kitidem "github.com/bds421/rho-kit/data/v2/idempotency"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/app/idempotency"
)

// counted answers with status and counts its calls.
func counted(status int, calls *int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		*calls++
		w.WriteHeader(status)
	})
}

func post(t *testing.T, h http.Handler, key, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/things", strings.NewReader(body))
	if key != "" {
		r.Header.Set(idempotency.Header, key)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func middleware(caller idempotency.Caller) func(http.Handler) http.Handler {
	return idempotency.Middleware(kitidem.NewMemoryStore(), caller, slog.New(slog.DiscardHandler))
}

func ada(*http.Request) string { return "person:ada" }

// A retry runs once; a 429 or 5xx is not kept, so its retry runs; a
// request without a key or a caller runs every time.
func TestOnlyKeptAnswersAreReplayed(t *testing.T) {
	for _, c := range []struct {
		name   string
		status int
		caller idempotency.Caller
		key    string
		want   int
	}{
		{"kept", http.StatusCreated, ada, "k", 1},
		{"rate limited", http.StatusTooManyRequests, ada, "k", 2},
		{"failed", http.StatusServiceUnavailable, ada, "k", 2},
		{"no key", http.StatusCreated, ada, "", 2},
		{"no caller", http.StatusCreated, func(*http.Request) string { return "" }, "k", 2},
	} {
		var calls int
		h := middleware(c.caller)(counted(c.status, &calls))
		post(t, h, c.key, "{}")
		post(t, h, c.key, "{}")
		if calls != c.want {
			t.Errorf("%s: %d calls, want %d", c.name, calls, c.want)
		}
	}
}

// The middleware's own refusals are problems of their types.
func TestRefusalsAreProblems(t *testing.T) {
	var calls int
	h := middleware(ada)(counted(http.StatusCreated, &calls))
	post(t, h, "k", `{"a":1}`)
	rec := post(t, h, "k", `{"a":2}`)
	if rec.Code != http.StatusUnprocessableEntity || rec.Header().Get("Content-Type") != "application/problem+json" ||
		!strings.Contains(rec.Body.String(), api.ProblemIdempotencyReused.URI()) {
		t.Errorf("reused: %d %s %s", rec.Code, rec.Header().Get("Content-Type"), rec.Body)
	}
	if rec := post(t, h, "has space", "{}"); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), api.ProblemInvalidRequest.URI()) {
		t.Errorf("invalid key: %d %s", rec.Code, rec.Body)
	}
	rec = post(t, h, "big", strings.Repeat("a", 1<<20+1))
	if rec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rec.Body.String(), api.ProblemTooLarge.URI()) {
		t.Errorf("too large: %d %s", rec.Code, rec.Body)
	}
}

// An answer its handler marks unkept (a vote on an anonymous poll) leaves
// nothing behind: the retry runs again, and the key holds no fingerprint
// of the first body, so another body under it is no reuse.
func TestAnUnkeptAnswerLeavesNothing(t *testing.T) {
	var calls int
	vote := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		api.Unkept(r.Context())
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"` + uuid.New().String() + `"}`))
	})
	h := idempotency.About("id", idempotency.Middleware(idempotency.InMemory(), ada, slog.New(slog.DiscardHandler))(vote))
	post(t, h, "k", `{"choice":"1"}`)
	rec := post(t, h, "k", `{"choice":"2"}`)
	if rec.Code != http.StatusOK || calls != 2 {
		t.Errorf("the retry with another body: %d after %d calls, want it run again", rec.Code, calls)
	}
}

// A retried create whose read cannot answer now (its module switched
// off) passes that answer on, so the client retries later; only a read
// that finds nothing makes it 410 created-gone.
func TestARetryWhoseReadCannotAnswerIsNotGone(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		read, want int
	}{
		{http.StatusOK, http.StatusCreated},
		{http.StatusServiceUnavailable, http.StatusServiceUnavailable},
		{http.StatusTooManyRequests, http.StatusTooManyRequests},
		{http.StatusNotFound, http.StatusGone},
	} {
		kept := idempotency.InMemory()
		kept.Reads(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(c.read)
		}), func(context.Context, string) bool { return true })
		create := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"` + uuid.New().String() + `"}`))
		})
		h := idempotency.About("get getThing /api/v1/things/{id}", idempotency.Middleware(kept, ada, slog.New(slog.DiscardHandler))(create))
		post(t, h, "k", "{}")
		rec := post(t, h, "k", "{}")
		if rec.Code != c.want || c.read == http.StatusServiceUnavailable && rec.Header().Get("Retry-After") != "30" {
			t.Errorf("read %d: got %d %v, want %d", c.read, rec.Code, rec.Header(), c.want)
		}
	}
}
