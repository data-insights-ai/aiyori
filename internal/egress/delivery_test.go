// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package egress_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/bds421/rho-kit/resilience/v2/retry"

	"github.com/data-insights-ai/aiyori/internal/egress"
)

// A delivery is retried after a random wait up to a doubling bound, or
// the Retry-After asked for, on a timeout, 408, 429 and 5xx, and fails at once on a refused address or another 4xx, or once
// its tries are used up.
func TestAnOutcomeRetriesWhatMaySucceedLater(t *testing.T) {
	t.Parallel()
	p := retry.Policy{MaxRetries: 2, BaseDelay: time.Second, MaxDelay: 3 * time.Second, Factor: 2, FullJitter: true}
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	cases := map[string]struct {
		attempts, status int
		err              error
		want             egress.DeliveryStatus
		wait             time.Duration
	}{
		"delivered":   {1, 200, nil, egress.DeliveryDelivered, 0},
		"5xx":         {1, 503, egress.ErrStatus, egress.DeliveryPending, time.Second},
		"429 again":   {2, 429, egress.ErrStatus, egress.DeliveryPending, 2 * time.Second},
		"Retry-After": {1, 429, &retry.StatusError{Status: 429, RetryAfter: 3 * time.Second}, egress.DeliveryPending, 3 * time.Second},
		"no answer":   {1, 0, errors.New("reset"), egress.DeliveryPending, time.Second},
		"404":         {1, 404, egress.ErrStatus, egress.DeliveryFailed, 0},
		"refused":     {1, 0, egress.ErrBlocked, egress.DeliveryPending, time.Second},
		"used up":     {3, 503, egress.ErrStatus, egress.DeliveryFailed, 0},
	}
	for name, c := range cases {
		got := egress.Outcome(p, egress.Attempt{Status: egress.DeliveryPending, Attempts: c.attempts}, now, c.status, c.err, now)
		if got.Status != c.want || got.StatusCode != c.status {
			t.Errorf("%s: %+v", name, got)
		}
		if c.wait != 0 && (got.NextAttemptAt == nil || got.NextAttemptAt.Before(now) || got.NextAttemptAt.After(now.Add(c.wait))) {
			t.Errorf("%s: next %v", name, got.NextAttemptAt)
		}
		if c.err != nil && got.Error == "" {
			t.Errorf("%s: no error told", name)
		}
	}
	asked := egress.Outcome(p, egress.Attempt{Attempts: 1}, now, 503, &retry.StatusError{Status: 503, RetryAfter: 3 * time.Second}, now)
	if asked.NextAttemptAt == nil || !asked.NextAttemptAt.Equal(now.Add(3*time.Second)) {
		t.Errorf("Retry-After: next %v, want what the receiver asked", asked.NextAttemptAt)
	}
}

// A signed body verifies with its secret within the replay window only.
func TestASignedRequestVerifiesWithinTheWindow(t *testing.T) {
	t.Parallel()
	now := time.Now()
	secret := egress.SecretOf(make([]byte, egress.MinKeyLength), []byte("0123456789abcdef"))
	h, err := egress.Signed(secret, []byte(`{}`), func() time.Time { return now }, "d1")
	if err != nil || h[egress.HeaderDelivery] != "d1" {
		t.Fatal(h, err)
	}
	if err := egress.Verify(secret, []byte(`{}`), h[egress.HeaderTimestamp], h[egress.HeaderSignature], now); err != nil {
		t.Error(err)
	}
	late := now.Add(egress.ReplayWindow + time.Second)
	if err := egress.Verify(secret, []byte(`{}`), h[egress.HeaderTimestamp], h[egress.HeaderSignature], late); !errors.Is(err, egress.ErrBadSignature) {
		t.Errorf("late: %v", err)
	}
}

// A delivery its paused receiver did not get waits about the pause and
// keeps its attempts, its last try included; one a day old fails.
func TestAPausedReceiverCostsNoAttemptForADay(t *testing.T) {
	t.Parallel()
	p := retry.Policy{MaxRetries: 2, BaseDelay: time.Second, MaxDelay: time.Hour, Factor: 2}
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	claimed := egress.Attempt{Status: egress.DeliveryPending, Attempts: 3}
	got := egress.Outcome(p, claimed, now.Add(-time.Hour), 0, egress.ErrReceiverDown, now)
	if got.Status != egress.DeliveryPending || got.Attempts != 2 || got.NextAttemptAt == nil || !got.NextAttemptAt.After(now) || got.Error == "" {
		t.Errorf("paused: %+v", got)
	}
	seen := egress.Attempt{Status: got.Status, Attempts: 3, Error: got.Error}
	again := egress.Outcome(p, seen, now, 0, egress.ErrReceiverDown, now)
	if !egress.Unchanged(seen, again) {
		t.Errorf("a second pause changes what is seen: %+v", again)
	}
	old := egress.Outcome(p, claimed, now.Add(-egress.MaxPausedAge), 0, egress.ErrReceiverDown, now)
	if old.Status != egress.DeliveryFailed || old.NextAttemptAt != nil || old.Attempts != 2 {
		t.Errorf("a day old: %+v", old)
	}
	for range 100 {
		if d := egress.Pause(); d < 30*time.Second || d > 90*time.Second {
			t.Fatalf("pause %v", d)
		}
	}
}

// Who is no admin reads a refused address like no answer, so the
// delivery log does not tell which internal names resolve.
func TestARefusedAddressReadsLikeNoAnswerToANonAdmin(t *testing.T) {
	t.Parallel()
	refused := egress.Attempt{Error: egress.Failure(0, egress.ErrBlocked)}.Plain()
	silent := egress.Attempt{Error: egress.Failure(0, errors.New("dial"))}.Plain()
	if refused.Error != silent.Error {
		t.Errorf("refused %q, no answer %q", refused.Error, silent.Error)
	}
	if got := (egress.Attempt{Error: egress.Failure(503, errors.New("x"))}).Plain(); got.Error != "status 503" {
		t.Errorf("a status reads %q", got.Error)
	}
	// Nor by the schedule: both are retried until no tries are left.
	p := retry.Policy{MaxRetries: 2, BaseDelay: time.Second, MaxDelay: 3 * time.Second, Factor: 2}
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	for attempts := 1; attempts <= 3; attempts++ {
		a := egress.Attempt{Status: egress.DeliveryPending, Attempts: attempts}
		refused := egress.Outcome(p, a, now, 0, egress.ErrBlocked, now).Plain()
		silent := egress.Outcome(p, a, now, 0, errors.New("dial"), now).Plain()
		if refused.Status != silent.Status || !reflect.DeepEqual(refused.NextAttemptAt, silent.NextAttemptAt) {
			t.Errorf("attempt %d: refused %+v, no answer %+v", attempts, refused, silent)
		}
	}
}
