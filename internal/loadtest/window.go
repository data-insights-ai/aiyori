// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package loadtest

import (
	"sync"
	"time"
)

// How often a browser refetches what events make stale
// (web/src/realtime/invalidator.ts): following the positions once per
// window after the first event, the newest page of the conversation on
// screen at once and then at most once per newestEvery.
const (
	costlyWindow = time.Second
	newestEvery  = 500 * time.Millisecond
)

// clock is time for the windows; tests run them without waiting.
type clock struct {
	now   func() time.Time
	after func(time.Duration, func())
}

var wallClock = clock{now: time.Now, after: func(d time.Duration, f func()) { time.AfterFunc(d, f) }}

// windowed runs run once per window: the first ask opens one of length,
// those during it join, and run runs as it closes.
type windowed struct {
	clock  clock
	length time.Duration
	run    func()

	mu   sync.Mutex
	open bool
}

func (w *windowed) ask() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.open {
		return
	}
	w.open = true
	w.clock.after(w.length, func() {
		w.mu.Lock()
		w.open = false
		w.mu.Unlock()
		w.run()
	})
}

// throttled runs run at once, unless it ran within every: then once
// more when every has passed since, whatever was asked meanwhile.
type throttled struct {
	clock clock
	every time.Duration
	run   func()

	mu   sync.Mutex
	last time.Time
	due  bool
}

func (t *throttled) ask() {
	t.mu.Lock()
	if t.due {
		t.mu.Unlock()
		return
	}
	now := t.clock.now()
	wait := t.last.Add(t.every).Sub(now)
	if t.last.IsZero() || wait <= 0 {
		t.last = now
		t.mu.Unlock()
		t.run()
		return
	}
	t.due = true
	t.mu.Unlock()
	t.clock.after(wait, func() {
		t.mu.Lock()
		t.due, t.last = false, t.clock.now()
		t.mu.Unlock()
		t.run()
	})
}
