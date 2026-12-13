// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package loadtest

import (
	"slices"
	"testing"
	"time"
)

// fakeClock runs what is scheduled when the test moves it past its time.
type fakeClock struct {
	at    time.Time
	queue []scheduled
}

type scheduled struct {
	at time.Time
	f  func()
}

func newFakeClock() *fakeClock { return &fakeClock{at: time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)} }

func (c *fakeClock) clock() clock {
	return clock{now: func() time.Time { return c.at }, after: func(d time.Duration, f func()) {
		c.queue = append(c.queue, scheduled{c.at.Add(d), f})
	}}
}

// to moves the clock to d after its start, running what came due.
func (c *fakeClock) to(start time.Time, d time.Duration) {
	end := start.Add(d)
	for {
		i := slices.IndexFunc(c.queue, func(s scheduled) bool { return !s.at.After(end) })
		if i < 0 {
			c.at = end
			return
		}
		for j, s := range c.queue {
			if s.at.Before(c.queue[i].at) {
				i = j
			}
		}
		s := c.queue[i]
		c.queue = slices.Delete(c.queue, i, i+1)
		c.at = s.at
		s.f()
	}
}

func TestABurstOfEventsCostsOneSyncPerWindow(t *testing.T) {
	c := newFakeClock()
	start := c.at
	var runs []time.Duration
	w := &windowed{clock: c.clock(), length: costlyWindow, run: func() { runs = append(runs, c.at.Sub(start)) }}
	for _, at := range []time.Duration{0, 100 * time.Millisecond, 900 * time.Millisecond, 1500 * time.Millisecond, 1600 * time.Millisecond} {
		c.to(start, at)
		w.ask()
	}
	c.to(start, 3*time.Second)
	if !slices.Equal(runs, []time.Duration{time.Second, 2500 * time.Millisecond}) {
		t.Errorf("syncs at %v, want at 1s and 2.5s", runs)
	}
}

func TestTheNewestPageIsReadAtOnceThenAtMostEveryHalfSecond(t *testing.T) {
	c := newFakeClock()
	start := c.at
	var runs []time.Duration
	n := &throttled{clock: c.clock(), every: newestEvery, run: func() { runs = append(runs, c.at.Sub(start)) }}
	for _, at := range []time.Duration{0, 100 * time.Millisecond, 200 * time.Millisecond, 700 * time.Millisecond, 2 * time.Second} {
		c.to(start, at)
		n.ask()
	}
	c.to(start, 3*time.Second)
	want := []time.Duration{0, 500 * time.Millisecond, time.Second, 2 * time.Second}
	if !slices.Equal(runs, want) {
		t.Errorf("reads at %v, want %v", runs, want)
	}
}
