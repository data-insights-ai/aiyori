// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package limits

import (
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	apphttp "github.com/bds421/rho-kit/app/http/v2"
	"github.com/bds421/rho-kit/app/v2"
	"github.com/bds421/rho-kit/httpx/v2/middleware/clientip"
	"github.com/bds421/rho-kit/httpx/v2/middleware/stack"
)

// inFlightServer serves handler as the api does: the in-flight limit of n
// slots at its phase inside the default stack with the api's options.
// inFlightServer serves handler behind the api's in-flight limit of n
// slots; around reaches each request right before the limit does.
func inFlightServer(t *testing.T, n int, handler http.Handler, around ...func(http.Handler) http.Handler) string {
	t.Helper()
	l := Transfer{Request: RequestTimeout, Deadline: TransferTimeout, Idle: time.Second, UploadMinRate: 64 << 10, DownloadMinRate: 64 << 10}
	opts := StackOptions(l, "/ws")
	loopback := clientip.ParseTrustedProxies([]string{"127.0.0.0/8", "::1/128"})
	installer, ok := apphttp.Module(apphttp.WithStackOptions(opts...), InFlight(n, loopback)).(app.MiddlewareInstaller)
	if !ok {
		t.Fatal("the http module installs no middleware")
	}
	phased := installer.PublicMiddleware()
	if len(phased) != 1 || phased[0].Phase != app.PhaseInFlight {
		t.Fatalf("phased middleware %+v", phased)
	}
	limited := phased[0].Func(handler)
	for _, wrap := range around {
		limited = wrap(limited)
	}
	srv := httptest.NewServer(stack.Default(limited, slog.New(slog.DiscardHandler),
		append(opts, stack.WithoutMetrics())...))
	t.Cleanup(srv.Close)
	return srv.URL
}

// A client that posts its body slowly to an anonymous operation holds no
// slot while it does: with a single slot, a signed-in person's request is
// answered meanwhile, not refused with 503.
func TestASlowAnonymousBodyDoesNotStarveASignedInRequest(t *testing.T) {
	url := inFlightServer(t, 1, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	body, send := io.Pipe()
	anonymous, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url+"/api/v1/login/options", body)
	if err != nil {
		t.Fatal(err)
	}
	anonymousStatus := make(chan int, 1)
	go func() {
		resp, err := http.DefaultClient.Do(anonymous)
		if err != nil {
			anonymousStatus <- 0
			return
		}
		_ = resp.Body.Close()
		anonymousStatus <- resp.StatusCode
	}()
	if _, err := send.Write([]byte(`{"email":`)); err != nil {
		t.Fatal(err)
	}

	signedIn, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url+"/api/v1/me", nil)
	if err != nil {
		t.Fatal(err)
	}
	signedIn.Header.Set("Authorization", "Bearer key")
	resp, err := http.DefaultClient.Do(signedIn)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("signed-in request: %d, want 204 while the anonymous body trickles", resp.StatusCode)
	}

	_, _ = send.Write([]byte(`"a@example.org"}`))
	_ = send.Close()
	if status := <-anonymousStatus; status != http.StatusNoContent {
		t.Errorf("anonymous request: %d once its body arrived", status)
	}
}

// heldServer is inFlightServer with its only slot held until the test
// ends.
func heldServer(t *testing.T) string {
	t.Helper()
	entered, release := make(chan struct{}), make(chan struct{})
	url := inFlightServer(t, 1, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/hold" {
			close(entered)
			<-release
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	held := make(chan struct{})
	go func() {
		defer close(held)
		do(t, http.MethodGet, url+"/api/v1/hold")
	}()
	<-entered
	t.Cleanup(func() { close(release); <-held })
	return url
}

// answeredWhileHeld checks that each of the patterns is named by exempt and
// answered while the only slot is held.
func answeredWhileHeld(t *testing.T, patterns []string, exempt func(*http.Request) bool) {
	t.Helper()
	if len(patterns) == 0 {
		t.Fatal("no operation to check")
	}
	url := heldServer(t)
	for _, pattern := range patterns {
		method, path, _ := strings.Cut(pattern, " ")
		path = regexp.MustCompile(`\{[^}]+\}`).ReplaceAllString(path, "x")
		if !exempt(httptest.NewRequestWithContext(t.Context(), method, path, nil)) {
			t.Errorf("%s is not exempt", pattern)
		}
		if status := do(t, method, url+path); status != http.StatusNoContent {
			t.Errorf("%s: %d with every slot held, want 204", pattern, status)
		}
	}
}

// An operation at the model's pace (the A2A call, under the agents
// module's own bound of follows at once) takes no slot: with the only slot
// held, each is still answered.
func TestPacedOperationsTakeNoSlot(t *testing.T) {
	answeredWhileHeld(t, Routes().paced, Paced)
	if Paced(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/me", nil)) {
		t.Error("Paced names the wrong operations")
	}
}

// An operation that takes a body larger than a message's (the contract's
// x-body-limit, an avatar, the logo) takes no slot and is not read ahead,
// so a few such bodies cannot spend the read-ahead budget of the others.
func TestLargeBodiesTakeNoSlot(t *testing.T) {
	large := []string{"PUT /api/v1/me/avatar", "PUT /api/v1/workspace/logo"}
	for pattern, limit := range Routes().limits {
		if limit > MaxMessageBody {
			large = append(large, pattern)
		}
	}
	answeredWhileHeld(t, large, LargeBody)
	for _, ordinary := range []string{"/api/v1/channels/x/messages", "/api/v1/login/options"} {
		if LargeBody(httptest.NewRequestWithContext(t.Context(), http.MethodPost, ordinary, nil)) {
			t.Errorf("%s is read ahead and takes a slot, yet LargeBody names it", ordinary)
		}
	}
}

// do sends a request with the test's context and returns its status, 0
// when it failed.
func do(t *testing.T, method, url string) int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

// Ordinary operations with a large body have LargeBodies slots of their
// own: with all of them held by slow bodies, one more is refused with 503
// while an ordinary request is still answered. (Uploads are streaming
// routes with their own deadlines and take neither.)
func TestLargeBodiesHaveTheirOwnBound(t *testing.T) {
	var method, path string
	for pattern, limit := range Routes().limits {
		if limit > MaxMessageBody && !slices.ContainsFunc(contractStreams(), func(s contractStream) bool { return s.pattern == pattern }) {
			method, path, _ = strings.Cut(pattern, " ")
			path = regexp.MustCompile(`\{[^}]+\}`).ReplaceAllString(path, "x")
			break
		}
	}
	if path == "" {
		t.Fatal("the contract has no ordinary operation with a large body")
	}
	entered, release := make(chan struct{}, LargeBodies), make(chan struct{})
	url := inFlightServer(t, 4, LimitBody(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == path {
			entered <- struct{}{}
			<-release
		}
		w.WriteHeader(http.StatusNoContent)
	})))
	held := make(chan struct{})
	for range LargeBodies {
		go func() {
			defer func() { held <- struct{}{} }()
			do(t, method, url+path)
		}()
	}
	defer func() {
		close(release)
		for range LargeBodies {
			<-held
		}
	}()
	for range LargeBodies {
		<-entered
	}

	if status := do(t, method, url+path); status != http.StatusServiceUnavailable {
		t.Errorf("large body %d: %d, want 503", LargeBodies+1, status)
	}
	if status := do(t, http.MethodPost, url+"/api/v1/channels/x/messages"); status != http.StatusNoContent {
		t.Errorf("ordinary request: %d while the large bodies are held, want 204", status)
	}
}

// One host cannot spend the body memory all requests share: its slow
// bodies, credentials or not, hold at most addressBodies, past which its
// next request is refused, while a signed-in person elsewhere is served.
func TestOneAddressCannotSpendTheBodyBudget(t *testing.T) {
	const holder, held = "203.0.113.9", 250 << 10
	charged := make(chan struct{}, 4)
	watch := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Forwarded-For") == holder {
				r.Body = &chargedAfter{ReadCloser: r.Body, size: held, charged: charged}
			}
			next.ServeHTTP(w, r)
		})
	}
	url := inFlightServer(t, 64, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}), watch)
	post := func(client string, body io.Reader) (*http.Response, error) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url+"/api/v1/channels/x/messages", body)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Forwarded-For", client)
		req.Header.Set("Authorization", "Bearer forged")
		return http.DefaultClient.Do(req)
	}
	holdBodies(t, 4, held, func(body io.Reader) { // four nearly fill the address's share
		if resp, err := post(holder, body); err == nil {
			_ = resp.Body.Close()
		}
	})

	// The held bodies reach the limit after the pipe takes them; once the
	// limit has charged all four, the host's next body cannot fit.
	for range 4 {
		select {
		case <-charged:
		case <-t.Context().Done():
			t.Fatal("the held bodies never reached the limit")
		}
	}
	resp, err := post(holder, strings.NewReader(strings.Repeat("x", 32<<10)))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("the same host past its share: %d, want 503", resp.StatusCode)
	}
	resp, err = post("198.51.100.4", strings.NewReader(`{"text":"hello"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("a signed-in request from elsewhere: %d, want 204", resp.StatusCode)
	}
}

// chargedAfter tells charged once the limit reads on after size bytes:
// it charges a chunk as its bytes arrive, so by then it holds them all.
type chargedAfter struct {
	io.ReadCloser
	size, read int
	charged    chan<- struct{}
}

func (c *chargedAfter) Read(p []byte) (int, error) {
	if c.read >= c.size {
		c.charged <- struct{}{}
		c.size = math.MaxInt // once
	}
	n, err := c.ReadCloser.Read(p)
	c.read += n
	return n, err
}

// holdBodies sends n bodies through send, each size bytes and then held
// open until the test ends.
func holdBodies(t *testing.T, n, size int, send func(io.Reader)) {
	t.Helper()
	var writers []*io.PipeWriter
	done := make(chan struct{}, n)
	t.Cleanup(func() {
		for _, w := range writers {
			_ = w.Close()
		}
		for range writers {
			<-done
		}
	})
	for range n {
		body, w := io.Pipe()
		writers = append(writers, w)
		go func() {
			defer func() { done <- struct{}{} }()
			send(body)
		}()
		if _, err := w.Write(make([]byte, size)); err != nil {
			t.Fatal(err)
		}
	}
}
