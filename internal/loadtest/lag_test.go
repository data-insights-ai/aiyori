// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package loadtest

import (
	"slices"
	"testing"
	"time"
)

func TestAnEventHeardBeforeItsPostCountsOnceThePostIsKnown(t *testing.T) {
	var got []time.Duration
	l := newLags(func(d time.Duration) { got = append(got, d) })
	sent := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	l.heard("m1", sent.Add(30*time.Millisecond)) // before postMessage answered
	if len(got) != 0 {
		t.Fatalf("a lag counted before its post was known: %v", got)
	}
	l.posted("m1", sent)
	l.heard("m1", sent.Add(50*time.Millisecond))
	if !slices.Equal(got, []time.Duration{30 * time.Millisecond, 50 * time.Millisecond}) {
		t.Errorf("lags %v, want 30ms then 50ms", got)
	}
	l.heard("m2", sent)
	l.forget(sent.Add(time.Second))
	l.posted("m2", sent)
	if len(got) != 2 || len(l.posts) != 1 {
		t.Errorf("a forgotten event counted, or a post was not kept: %v, %d posts", got, len(l.posts))
	}
}
