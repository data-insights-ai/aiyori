// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package unrecorded_test

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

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
	mux.Handle("POST "+unrecorded.Path, unrecorded.Handler(logger, next, unrecorded.Default))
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
	h, log := served(func(http.ResponseWriter, *http.Request) { t.Error("9 KiB reached the service") })
	if w := post(t, h, unrecorded.Path, strings.Repeat("x", 9<<10)); w.Code != http.StatusRequestEntityTooLarge || log.Len() != 0 {
		t.Errorf("9 KiB: %d, logged %q, want 413 and nothing", w.Code, log)
	}
}

// slowBody says when it is first read and has nothing until the test ends.
type slowBody struct {
	reading chan<- struct{}
	end     <-chan struct{}
}

func (b slowBody) Read([]byte) (int, error) {
	b.reading <- struct{}{}
	<-b.end
	return 0, io.ErrUnexpectedEOF
}

// Senders that never finish their ballot, more than are checked at once,
// keep nobody else from voting.
func TestSlowSendersTakeNoTurn(t *testing.T) {
	t.Parallel()
	h := unrecorded.Handler(slog.Default(), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }),
		unrecorded.Bounds{Read: time.Hour, AtOnce: 2, Wait: time.Hour, Check: time.Hour})
	reading, end := make(chan struct{}), make(chan struct{})
	var slow sync.WaitGroup
	for range 5 {
		slow.Go(func() {
			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, unrecorded.Path, slowBody{reading, end})
			h.ServeHTTP(httptest.NewRecorder(), r)
		})
		<-reading
	}
	if w := post(t, h, unrecorded.Path, "{}"); w.Code != http.StatusNoContent {
		t.Errorf("a whole ballot beside slow ones: %d, want 204", w.Code)
	}
	close(end)
	slow.Wait()
}

// A connection that stops in the middle of its ballot is answered and
// given up.
func TestAnUnfinishedBallotIsGivenUp(t *testing.T) {
	t.Parallel()
	never := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("half a ballot reached the service") })
	server := httptest.NewServer(unrecorded.Handler(slog.Default(), never,
		unrecorded.Bounds{Read: time.Millisecond, AtOnce: 1, Check: time.Hour}))
	defer server.Close()
	var dialer net.Dialer
	conn, err := dialer.DialContext(t.Context(), "tcp", server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := io.WriteString(conn, "POST "+unrecorded.Path+" HTTP/1.1\r\nHost: a\r\nContent-Length: 100\r\n\r\n{"); err != nil {
		t.Fatal(err)
	}
	answer, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = answer.Body.Close() }()
	if answer.StatusCode != http.StatusRequestTimeout || !answer.Close {
		t.Errorf("%d, closing %t, want 408 and the connection closed", answer.StatusCode, answer.Close)
	}
}

// A ballot waits a moment for its turn, and is told to come again only
// after that.
func TestABallotWaitsForItsTurn(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := unrecorded.Handler(slog.Default(), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			time.Sleep(2 * time.Second) // the bubble's clock
			w.WriteHeader(http.StatusNoContent)
		}), unrecorded.Bounds{AtOnce: 1, Wait: 3 * time.Second, Check: time.Minute})
		codes := make(chan int, 3)
		for range 3 {
			go func() { codes <- post(t, h, unrecorded.Path, "{}").Code }()
		}
		got := []int{<-codes, <-codes, <-codes}
		slices.Sort(got)
		// Done after 2 s and 4 s; the third gave up after 3 s.
		if want := []int{http.StatusNoContent, http.StatusNoContent, http.StatusServiceUnavailable}; !slices.Equal(got, want) {
			t.Errorf("answers %v, want %v", got, want)
		}
	})
}

// net/http logs a panic with the address of the connection: this one is
// recovered before, and logged as any fault.
func TestAPanicIsLoggedWithoutItsSender(t *testing.T) {
	t.Parallel()
	h, log := served(func(http.ResponseWriter, *http.Request) { panic("ballot of key k9") })
	server := httptest.NewUnstartedServer(h)
	var outside bytes.Buffer
	server.Config.ErrorLog = slog.NewLogLogger(slog.NewTextHandler(&outside, nil), slog.LevelError)
	server.Start()
	r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+unrecorded.Path, strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	answer, err := server.Client().Do(r)
	server.Close() // both logs are written
	if err != nil {
		t.Fatalf("no answer: %v; net/http logged %q", err, &outside)
	}
	_ = answer.Body.Close()
	if answer.StatusCode != http.StatusInternalServerError || outside.Len() != 0 {
		t.Errorf("%d, net/http logged %q, want 500 and nothing", answer.StatusCode, &outside)
	}
	if line := log.String(); !strings.Contains(line, "could not be stored") || strings.Contains(line, "k9") || strings.Contains(line, "127.0.0.1") {
		t.Errorf("logged %q, want a line that names nothing", line)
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
