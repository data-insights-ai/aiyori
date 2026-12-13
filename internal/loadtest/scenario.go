// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package loadtest

import (
	"fmt"
	"math"
	"math/rand/v2"
	"sync"
	"time"
)

// maxWatched is how many people a person's connection watches the
// presence of: its team, as a sidebar shows about that many.
const maxWatched = 20

// readsCompanyEvery: every that many people has the company-wide channel
// open instead of its team's.
const readsCompanyEvery = 10

// teams is how many team channels people people in teams of team need.
func teams(people, team int) int { return (people + team - 1) / team }

// teamOf is the team of the i-th person.
func teamOf(i, team int) int { return i / team }

// watched are the people the i-th person watches: its team but itself,
// at most maxWatched.
func watched(i, people, team int) []int {
	first := teamOf(i, team) * team
	var out []int
	for j := first; j < min(first+team, people) && len(out) < maxWatched; j++ {
		if j != i {
			out = append(out, j)
		}
	}
	return out
}

// readsCompany reports whether the i-th person has the company-wide
// channel open, so its connection subscribes to it.
func readsCompany(i int) bool { return i%readsCompanyEvery == readsCompanyEvery-1 }

// postKind is where a post goes: the company-wide channel or the team's,
// as a thread's first message or a reply in one.
type postKind struct{ large, reply bool }

func choosePost(r *rand.Rand, large, replies float64) postKind {
	return postKind{large: r.Float64() < large, reply: r.Float64() < replies}
}

// gap is the wait before the next of events that come at rate a second,
// each independent of the others (exponential).
func gap(r *rand.Rand, rate float64) time.Duration {
	return time.Duration(r.ExpFloat64() / rate * float64(time.Second))
}

// rateFor is the overall rate with active of people connected: each
// person posts at the same rate whether all are connected or not.
func rateFor(rate float64, active, people int) float64 {
	return rate * float64(active) / float64(people)
}

// rampActive is how many people a ramp has connected in its k-th step,
// from 0.
func rampActive(step, k, people int) int { return min(step*(k+1), people) }

// degraded says why a ramp's step is past what the server handles well:
// its p95 above maxP95, the p95 of its push lag above maxPushP95 (a
// realtime backlog, which no request shows) or its share of failed
// requests above maxErrors; empty when it is not.
func degraded(w *Window, maxP95, maxPushP95 time.Duration, maxErrors float64) string {
	total, failed := w.Requests()
	if p95 := w.P95(); p95 > maxP95 {
		return fmt.Sprintf("p95 %s above %s", p95.Round(time.Millisecond), maxP95)
	}
	if lag := w.Lag.quantile(0.95); lag > maxPushP95 {
		return fmt.Sprintf("push lag p95 %s above %s", lag.Round(time.Millisecond), maxPushP95)
	}
	if total > 0 && float64(failed)/float64(total) > maxErrors {
		return fmt.Sprintf("%d of %d requests failed, above %.1f %%", failed, total, maxErrors*100)
	}
	return ""
}

// chance is a random source many goroutines share; the simulation needs
// no unpredictable numbers, only spread ones.
type chance struct {
	mu sync.Mutex
	r  *rand.Rand
}

func newChance(seed uint64) *chance {
	return &chance{r: rand.New(rand.NewPCG(seed, math.MaxUint32))} //nolint:gosec // a simulation's choices, no secret
}

func (c *chance) with(f func(*rand.Rand)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f(c.r)
}

func (c *chance) below(p float64) bool {
	var hit bool
	c.with(func(r *rand.Rand) { hit = r.Float64() < p })
	return hit
}

func (c *chance) intN(n int) int {
	var i int
	c.with(func(r *rand.Rand) { i = r.IntN(n) })
	return i
}
