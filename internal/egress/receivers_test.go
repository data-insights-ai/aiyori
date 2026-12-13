// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package egress_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bds421/rho-kit/resilience/v2/retry"

	"github.com/data-insights-ai/aiyori/internal/egress"
)

// deliver sends one delivery of receiver to target.
func deliver(t *testing.T, c *egress.Client, receiver, target string) (egress.Response, error) {
	t.Helper()
	return c.Send(t.Context(), egress.Request{URL: target, Body: []byte(`{}`), Internal: true, Receiver: receiver})
}

// Two receivers on one host, as two webhooks of different people to the
// same service: the one whose endpoint answers 5xx five times in a row is
// not called for a while (ErrReceiverDown), and the other still gets its
// deliveries.
func TestAReceiverThatIsDownPausesOnlyItself(t *testing.T) {
	t.Parallel()
	var failing atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/broken" {
			failing.Add(1)
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	t.Cleanup(srv.Close)
	c := egress.New(allow(hostOf(t, srv.URL)))
	for range 5 {
		resp, err := deliver(t, c, "hook-a", srv.URL+"/broken")
		if err != nil || resp.Status != http.StatusServiceUnavailable {
			t.Fatalf("a failing call: %d, %v", resp.Status, err)
		}
	}
	_, err := deliver(t, c, "hook-a", srv.URL+"/broken")
	if !errors.Is(err, egress.ErrReceiverDown) || failing.Load() != 5 {
		t.Errorf("after five failures: %v, %d calls", err, failing.Load())
	}
	resp, err := deliver(t, c, "hook-b", srv.URL+"/fine")
	if err != nil || resp.Status != http.StatusOK {
		t.Errorf("the other receiver on the host: %d, %v", resp.Status, err)
	}
	// The same URL of another owner is another receiver too.
	resp, err = deliver(t, c, "hook-c", srv.URL+"/broken")
	if err != nil || resp.Status != http.StatusServiceUnavailable {
		t.Errorf("another owner's receiver at that URL: %d, %v", resp.Status, err)
	}
}

// A receiver that answers, but each time slower than receiverSlow, pauses
// as one that does not answer; the answers still reach the deliveries.
func TestASlowReceiverPauses(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(srv.Close)
	c := egress.New(allow(hostOf(t, srv.URL)), egress.WithReceiverSlow(time.Nanosecond))
	for range 5 {
		if resp, err := deliver(t, c, "hook-a", srv.URL); err != nil || resp.Status != http.StatusOK {
			t.Fatalf("a slow answer: %d, %v", resp.Status, err)
		}
	}
	if _, err := deliver(t, c, "hook-a", srv.URL); !errors.Is(err, egress.ErrReceiverDown) {
		t.Errorf("after five slow answers: %v, want ErrReceiverDown", err)
	}
}

// A refused internal address and an unreachable listed one read alike to
// a non-admin in every delivery, past the pause: status, attempts, next
// attempt and error.
func TestARefusedAndAnUnreachableReceiverReadAlike(t *testing.T) {
	t.Parallel()
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close() // listed, but nothing answers there
	c := egress.New(allow(hostOf(t, gone.URL)))
	refused, unreachable := "http://10.20.30.40:8080/hook", gone.URL+"/hook"
	created := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	for n := 1; n <= 8; n++ {
		read := func(target string) egress.Attempt {
			resp, err := deliver(t, c, "hook "+target, target)
			return egress.Outcome(egress.DefaultRetryPolicy, egress.Attempt{Status: egress.DeliveryPending, Attempts: n}, created, resp.Status, err, created).Plain()
		}
		a, b := read(refused), read(unreachable)
		if a.Status != b.Status || a.Attempts != b.Attempts || a.Error != b.Error || (a.NextAttemptAt == nil) != (b.NextAttemptAt == nil) {
			t.Fatalf("delivery %d: refused %+v, unreachable %+v", n, a, b)
		}
		if n > 5 && a.Attempts != n-1 {
			t.Errorf("delivery %d: %+v, want the receiver paused", n, a)
		}
	}
}

// A delivery whose context already ended fails with that, and sends nothing.
func TestADeliveryAfterItsContextEndedFails(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	c := egress.New(allow(hostOf(t, srv.URL)))
	_, err := c.Send(ctx, egress.Request{URL: srv.URL, Body: []byte(`{}`), Internal: true, Receiver: "hook-a"})
	if !errors.Is(err, context.Canceled) || calls.Load() != 0 {
		t.Errorf("err %v after %d calls, want context.Canceled and none", err, calls.Load())
	}
}

// A 429 asks to wait: its Retry-After reaches the delivery, and it does
// not count as the receiver being down.
func TestARetryAfterIsHeard(t *testing.T) {
	t.Parallel()
	busy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	t.Cleanup(busy.Close)
	c := egress.New(allow(hostOf(t, busy.URL)))
	for range 6 {
		resp, err := deliver(t, c, "hook", busy.URL)
		if err != nil || resp.RetryAfter != 2*time.Minute {
			t.Fatalf("a busy receiver: %+v, %v", resp, err)
		}
	}
	_, err := egress.Accepted(deliver(t, c, "hook", busy.URL))
	if s, ok := errors.AsType[*retry.StatusError](err); !ok || s.RetryAfter != 2*time.Minute || !errors.Is(err, egress.ErrStatus) {
		t.Errorf("the delivery's error: %v", err)
	}
}
