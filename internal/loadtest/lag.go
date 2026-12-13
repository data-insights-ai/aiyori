// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package loadtest

import (
	"sync"
	"time"
)

// lags matches posts with the message.posted events that tell of them:
// the poster learns the message's id from postMessage's answer, which may
// come after another connection already heard it, so an event of an id
// not yet posted waits for it.
type lags struct {
	mu    sync.Mutex
	posts map[string]time.Time
	early map[string][]time.Time
	lag   func(time.Duration)
}

func newLags(lag func(time.Duration)) *lags {
	return &lags{posts: map[string]time.Time{}, early: map[string][]time.Time{}, lag: lag}
}

// posted records that the post of id was sent at, and the lags of the
// events heard before.
func (l *lags) posted(id string, at time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.posts[id] = at
	for _, heard := range l.early[id] {
		l.lag(heard.Sub(at))
	}
	delete(l.early, id)
}

// heard records that a connection heard of id at.
func (l *lags) heard(id string, at time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if sent, ok := l.posts[id]; ok {
		l.lag(at.Sub(sent))
		return
	}
	l.early[id] = append(l.early[id], at)
}

// forget drops the posts sent and the events heard before: what comes of
// them later is too late to matter, or of a post that failed.
func (l *lags) forget(before time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for id, at := range l.posts {
		if at.Before(before) {
			delete(l.posts, id)
		}
	}
	for id, times := range l.early {
		if times[0].Before(before) {
			delete(l.early, id)
		}
	}
}
