// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package unrecorded_test

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bds421/rho-kit/httpx/v2/middleware/stack"
	"go.opentelemetry.io/otel/trace"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/app/unrecorded"
)

var errRefused = errors.New("refused")

// served is rho-kit's stack around next with the ballots taken out, and
// everything it logs, down to debug.
func served(next http.HandlerFunc) (http.Handler, *bytes.Buffer) {
	var log bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	mux := http.NewServeMux()
	mux.Handle("POST "+unrecorded.Path, unrecorded.Handler(next))
	mux.HandleFunc("/", func(http.ResponseWriter, *http.Request) {})
	var ballots unrecorded.Outer
	return stack.Default(ballots.Serve(mux), logger, stack.WithOuter(ballots.Middleware)), &log
}

func post(t *testing.T, h http.Handler, path, body string, header ...string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Request-Id", "from-the-proxy")
	for i := 0; i < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// A ballot leaves no line in the log, no request id and no span that is
// exported, unlike the request beside it.
func TestABallotIsNotRecorded(t *testing.T) {
	t.Parallel()
	var span trace.SpanContext
	h, log := served(func(w http.ResponseWriter, r *http.Request) {
		span = trace.SpanContextFromContext(r.Context())
		w.WriteHeader(http.StatusNoContent)
	})
	w := post(t, h, unrecorded.Path, "{}")
	if w.Code != http.StatusNoContent || log.Len() != 0 {
		t.Errorf("%d, logged %q, want 204 and nothing", w.Code, log)
	}
	if !span.IsValid() || span.IsSampled() {
		t.Errorf("span %+v, want a parent that is not sampled", span)
	}
	if id := w.Header().Get("X-Request-Id"); id != "" {
		t.Errorf("answered with request id %q", id)
	}
	if post(t, h, "/api/v1/other", "{}"); !strings.Contains(log.String(), "from-the-proxy") {
		t.Errorf("logged %q, want the request beside it", log)
	}
}

func TestABallotThatNamesItsSenderIsRefused(t *testing.T) {
	t.Parallel()
	h, log := served(func(http.ResponseWriter, *http.Request) { t.Error("the ballot reached the service") })
	for name, header := range map[string][]string{
		"a session": {"Cookie", "aiyori_session=s"}, "any cookie": {"Cookie", "a=b"}, "a key": {"Authorization", "Bearer k"},
	} {
		if w := post(t, h, unrecorded.Path, "{}", header...); w.Code != http.StatusUnprocessableEntity || log.Len() != 0 {
			t.Errorf("%s: %d, logged %q, want 422 and nothing", name, w.Code, log)
		}
	}
}

func TestABallotIsBounded(t *testing.T) {
	t.Parallel()
	var err error
	h, _ := served(func(_ http.ResponseWriter, r *http.Request) { _, err = io.ReadAll(r.Body) })
	post(t, h, unrecorded.Path, strings.Repeat("x", 9<<10))
	if _, ok := errors.AsType[*http.MaxBytesError](err); !ok {
		t.Errorf("9 KiB: %v, want it cut off", err)
	}
}

// A refusal is answered and not logged; a fault is logged without a word
// of the request.
func TestAFailedBallotIsLoggedWithoutTheRequest(t *testing.T) {
	t.Parallel()
	var log bytes.Buffer
	problem := unrecorded.Problem(slog.New(slog.NewTextHandler(&log, nil)),
		func(err error) (int, bool) { return http.StatusConflict, errors.Is(err, errRefused) },
		func(w http.ResponseWriter, _ error, status int) { api.WriteProblem(w, api.StatusProblem(status), "") })
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, unrecorded.Path, nil)
	w := httptest.NewRecorder()
	problem(w, r, errRefused)
	if w.Code != http.StatusConflict || log.Len() != 0 {
		t.Errorf("refused: %d, logged %q", w.Code, &log)
	}
	w = httptest.NewRecorder()
	problem(w, r, errors.New("insert ballot of key k9: down"))
	if w.Code != http.StatusInternalServerError || log.Len() == 0 || strings.Contains(log.String(), "k9") || strings.Contains(log.String(), unrecorded.Path) {
		t.Errorf("failed: %d, logged %q, want 500 and a line that names nothing", w.Code, &log)
	}
}
