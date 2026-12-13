// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package loadtest

import (
	"math"
	"slices"
	"sync"
	"time"
)

// growth is how much each histogram bucket is wider than the one before:
// a percentile is off by at most 2 %, whatever the scale.
const growth = 1.02

// histogram counts durations in buckets that grow by growth from a
// microsecond, so it holds a soak's hours in a few hundred counters.
type histogram struct {
	counts map[int]int64
	n      int64
	max    time.Duration
}

func newHistogram() *histogram { return &histogram{counts: map[int]int64{}} }

func bucket(d time.Duration) int {
	us := float64(d) / float64(time.Microsecond)
	if us <= 1 {
		return 0
	}
	return int(math.Ceil(math.Log(us) / math.Log(growth)))
}

func upper(b int) time.Duration {
	return time.Duration(math.Pow(growth, float64(b)) * float64(time.Microsecond))
}

func (h *histogram) add(d time.Duration) {
	h.counts[bucket(d)]++
	h.n++
	h.max = max(h.max, d)
}

func (h *histogram) merge(o *histogram) {
	for b, c := range o.counts {
		h.counts[b] += c
	}
	h.n += o.n
	h.max = max(h.max, o.max)
}

// quantile is the duration q of the counted ones are at or below, to the
// bucket's upper bound, and never above the largest counted.
func (h *histogram) quantile(q float64) time.Duration {
	if h.n == 0 {
		return 0
	}
	keys := slices.Sorted(func(yield func(int) bool) {
		for b := range h.counts {
			if !yield(b) {
				return
			}
		}
	})
	rank := int64(math.Ceil(q * float64(h.n)))
	var seen int64
	for _, b := range keys {
		seen += h.counts[b]
		if seen >= rank {
			return min(upper(b), h.max)
		}
	}
	return h.max
}

// opStats is what one operation did: its latencies and its failures by
// status, 0 for a request that got no answer.
type opStats struct {
	latency  *histogram
	failures map[int]int64
}

func newOpStats() *opStats { return &opStats{latency: newHistogram(), failures: map[int]int64{}} }

func (s *opStats) merge(o *opStats) {
	s.latency.merge(o.latency)
	for code, n := range o.failures {
		s.failures[code] += n
	}
}

func (s *opStats) failed() int64 {
	var n int64
	for _, c := range s.failures {
		n += c
	}
	return n
}

// Window is what happened in one report's interval, or the whole run.
type Window struct {
	Ops map[string]*opStats
	// Lag is how long a post took from its request to each connection
	// that heard message.posted for it.
	Lag *histogram
	// Events are the realtime events heard, by type.
	Events map[string]int64
	Length time.Duration
}

func newWindow() *Window {
	return &Window{Ops: map[string]*opStats{}, Lag: newHistogram(), Events: map[string]int64{}}
}

func (w *Window) op(name string) *opStats {
	s, ok := w.Ops[name]
	if !ok {
		s = newOpStats()
		w.Ops[name] = s
	}
	return s
}

func (w *Window) merge(o *Window) {
	for name, s := range o.Ops {
		w.op(name).merge(s)
	}
	w.Lag.merge(o.Lag)
	for t, n := range o.Events {
		w.Events[t] += n
	}
	w.Length += o.Length
}

// Requests are the window's requests and how many of them failed.
func (w *Window) Requests() (total, failed int64) {
	for _, s := range w.Ops {
		total += s.latency.n
		failed += s.failed()
	}
	return total, failed
}

// P95 is the 95th percentile of every request of the window.
func (w *Window) P95() time.Duration {
	all := newHistogram()
	for _, s := range w.Ops {
		all.merge(s.latency)
	}
	return all.quantile(0.95)
}

// Recorder collects a run's measurements from every person at once; Cut
// hands out the window since the last cut and keeps the total.
type Recorder struct {
	mu      sync.Mutex
	now     func() time.Time
	window  *Window
	started time.Time
	total   *Window
}

// NewRecorder starts the first window now.
func NewRecorder(now func() time.Time) *Recorder {
	return &Recorder{now: now, window: newWindow(), total: newWindow(), started: now()}
}

// Request records one request of op: how long it took and its status,
// 0 when it got no answer; a status from 400 counts as a failure.
func (r *Recorder) Request(op string, took time.Duration, status int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.window.op(op)
	s.latency.add(took)
	if status == 0 || status >= 400 {
		s.failures[status]++
	}
}

// Failed records a request of op that failed with code, whatever it is:
// a realtime command's refusal by Centrifuge's code, 0 for no answer.
func (r *Recorder) Failed(op string, took time.Duration, code int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.window.op(op)
	s.latency.add(took)
	s.failures[code]++
}

// Lag records how long a post took to reach a connection.
func (r *Recorder) Lag(d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.window.Lag.add(d)
}

// Event counts a realtime event heard.
func (r *Recorder) Event(kind string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.window.Events[kind]++
}

// Cut ends the current window and returns it; the total keeps it.
func (r *Recorder) Cut() *Window {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	w := r.window
	w.Length = now.Sub(r.started)
	r.total.merge(w)
	r.window, r.started = newWindow(), now
	return w
}

// Total is every window cut so far.
func (r *Recorder) Total() *Window {
	r.mu.Lock()
	defer r.mu.Unlock()
	t := newWindow()
	t.merge(r.total)
	return t
}
