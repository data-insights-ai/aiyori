// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package loadtest

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

func TestPeopleWatchTheirTeam(t *testing.T) {
	if got := teams(1001, 20); got != 51 {
		t.Errorf("teams(1001, 20) = %d, want 51", got)
	}
	if got := watched(21, 1000, 20); len(got) != 19 || slices.Contains(got, 21) || got[0] != 20 || got[18] != 39 {
		t.Errorf("person 21 watches %v, want 20 to 39 but itself", got)
	}
	if got := watched(1000, 1001, 20); len(got) != 0 {
		t.Errorf("the only person of the last team watches %v", got)
	}
	if got := watched(0, 100, 50); len(got) != maxWatched {
		t.Errorf("in a team of 50 a person watches %d, want %d", len(got), maxWatched)
	}
	var company int
	for i := range 1000 {
		if readsCompany(i) {
			company++
		}
	}
	if company != 100 {
		t.Errorf("%d of 1000 read the company-wide channel, want 100", company)
	}
}

func TestPostsSpreadAsConfigured(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	var large, replies int
	const n = 100000
	for range n {
		k := choosePost(r, 0.05, 0.15)
		if k.large {
			large++
		}
		if k.reply {
			replies++
		}
	}
	if math.Abs(float64(large)/n-0.05) > 0.005 || math.Abs(float64(replies)/n-0.15) > 0.005 {
		t.Errorf("%d large, %d replies of %d", large, replies, n)
	}
	var sum time.Duration
	for range n {
		sum += gap(r, 20)
	}
	if mean := sum / n; mean < 48*time.Millisecond || mean > 52*time.Millisecond {
		t.Errorf("mean gap at 20/s = %v, want 50ms", mean)
	}
}

func TestARampStepsUpToEveryone(t *testing.T) {
	got := []int{rampActive(100, 0, 250), rampActive(100, 1, 250), rampActive(100, 2, 250), rampActive(100, 5, 250)}
	if !slices.Equal(got, []int{100, 200, 250, 250}) {
		t.Errorf("steps %v", got)
	}
	if got := rateFor(20, 250, 1000); got != 5 {
		t.Errorf("rate with a quarter connected = %v, want 5", got)
	}
}

func TestAStepDegradesOnLatencyPushLagOrErrors(t *testing.T) {
	fast := newWindow()
	for range 100 {
		fast.op("syncChanges").latency.add(10 * time.Millisecond)
	}
	if why := degraded(fast, 500*time.Millisecond, 2*time.Second, 0.01); why != "" {
		t.Errorf("a fast step degraded: %s", why)
	}
	fast.op("postMessage").latency.add(time.Millisecond)
	fast.op("postMessage").failures[500] = 2
	if why := degraded(fast, 500*time.Millisecond, 2*time.Second, 0.01); why == "" {
		t.Error("2 failures of 101 did not degrade at 1 %")
	}
	slow := newWindow()
	for range 10 {
		slow.op("listMyChannels").latency.add(time.Second)
	}
	if why := degraded(slow, 500*time.Millisecond, 2*time.Second, 0.01); why == "" {
		t.Error("a p95 of a second did not degrade at 500ms")
	}
	behind := newWindow()
	behind.op("postMessage").latency.add(10 * time.Millisecond)
	for range 10 {
		behind.Lag.add(5 * time.Second)
	}
	if why := degraded(behind, 500*time.Millisecond, 2*time.Second, 0.01); why == "" {
		t.Error("a push lag p95 of 5s did not degrade at 2s")
	}
}
