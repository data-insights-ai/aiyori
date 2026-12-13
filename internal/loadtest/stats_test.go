// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package loadtest

import (
	"testing"
	"time"
)

func TestAQuantileIsWithinItsBucket(t *testing.T) {
	h := newHistogram()
	for i := 1; i <= 1000; i++ {
		h.add(time.Duration(i) * time.Millisecond)
	}
	for _, tc := range []struct {
		q    float64
		want time.Duration
	}{{0.5, 500 * time.Millisecond}, {0.95, 950 * time.Millisecond}, {0.99, 990 * time.Millisecond}, {1, time.Second}} {
		got := h.quantile(tc.q)
		if got < tc.want || float64(got) > float64(tc.want)*growth {
			t.Errorf("quantile %v = %v, want %v to %v", tc.q, got, tc.want, time.Duration(float64(tc.want)*growth))
		}
	}
	if h.quantile(1) != time.Second || h.max != time.Second {
		t.Errorf("the largest is %v, max %v: neither may pass what was counted", h.quantile(1), h.max)
	}
}

func TestAnEmptyHistogramSaysZero(t *testing.T) {
	if got := newHistogram().quantile(0.99); got != 0 {
		t.Errorf("quantile of nothing = %v", got)
	}
}

func TestTheRecorderCutsWindowsAndKeepsTheTotal(t *testing.T) {
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	r := NewRecorder(func() time.Time { return now })
	r.Request("postMessage", 10*time.Millisecond, 201)
	r.Request("postMessage", 20*time.Millisecond, 429)
	r.Request("syncChanges", time.Millisecond, 0)
	r.Failed("subscribe", time.Millisecond, 111)
	r.Lag(5 * time.Millisecond)
	r.Event("message.posted")
	now = now.Add(time.Minute)
	first := r.Cut()
	if total, failed := first.Requests(); total != 4 || failed != 3 {
		t.Errorf("first window: %d requests, %d failed; want 4, 3", total, failed)
	}
	if got := first.Ops["postMessage"].failures; got[429] != 1 || len(got) != 1 {
		t.Errorf("postMessage failures %v, want one 429", got)
	}
	if first.Ops["syncChanges"].failures[0] != 1 || first.Ops["subscribe"].failures[111] != 1 {
		t.Error("a request without an answer counts as 0, a refusal by its code")
	}
	if first.Length != time.Minute || first.Lag.n != 1 || first.Events["message.posted"] != 1 {
		t.Errorf("first window: length %v, lags %d, events %v", first.Length, first.Lag.n, first.Events)
	}
	r.Request("postMessage", time.Millisecond, 201)
	now = now.Add(time.Minute)
	if total, _ := r.Cut().Requests(); total != 1 {
		t.Errorf("the second window holds %d requests, want only its own 1", total)
	}
	total := r.Total()
	if n, failed := total.Requests(); n != 5 || failed != 3 || total.Length != 2*time.Minute {
		t.Errorf("total: %d requests, %d failed over %v", n, failed, total.Length)
	}
}
