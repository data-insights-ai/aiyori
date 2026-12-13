// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package loadtest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/realtimeclient"
)

// starting is how many people load their tab at once, so a step does not
// open all its connections in the same instant.
const starting = 20

// forgetAfter: a post's lag counts only if it arrives within this.
const forgetAfter = 2 * time.Minute

// posterLook is how often a poster looks at the rate again.
const posterLook = time.Second

// runner is one run: the people, what they share, and what it measures.
type runner struct {
	cfg     Config
	state   *state
	rp      relyingParty
	client  *client
	sockets *http.Client
	rec     *Recorder
	lags    *lags
	chance  *chance
	roots   *roots
	out     io.Writer
	obs     *observer

	mu     sync.Mutex
	active []*person
	posts  atomic.Int64
}

// refused records a realtime command: its failure by Centrifuge's code,
// 0 for none.
func (r *runner) refused(op string, took time.Duration, err error) {
	switch e, ok := realtimeclient.Refused(err); {
	case err == nil:
		r.rec.Request(op, took, 200)
	case ok:
		r.rec.Failed(op, took, e.Code)
	default:
		r.rec.Failed(op, took, 0)
	}
}

// activate starts people up to n, starting at a time at most.
func (r *runner) activate(ctx context.Context, n int) {
	r.mu.Lock()
	from := len(r.active)
	for i := from; i < n; i++ {
		r.active = append(r.active, newPerson(r, i))
	}
	fresh := r.active[from:n]
	r.mu.Unlock()
	gate := make(chan struct{}, starting)
	for _, p := range fresh {
		gate <- struct{}{}
		go func() {
			loaded := make(chan struct{})
			go func() {
				if err := p.live(ctx, loaded); err != nil && ctx.Err() == nil {
					_, _ = fmt.Fprintf(r.out, "person %d: %v\n", p.i, err)
				}
			}()
			select {
			case <-loaded:
			case <-ctx.Done():
			}
			<-gate
		}()
	}
}

func (r *runner) someone() *person {
	r.mu.Lock()
	active := r.active
	r.mu.Unlock()
	if len(active) == 0 {
		return nil
	}
	return active[r.chance.intN(len(active))]
}

func (r *runner) connected() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.active)
}

// poster has a random active person post at the run's rate, and react at
// Reactions times that rate.
func (r *runner) poster(ctx context.Context, rate float64, act func(context.Context, *person)) {
	for ctx.Err() == nil {
		now := rateFor(rate, r.connected(), r.cfg.People)
		var wait time.Duration
		r.chance.with(func(rnd *rand.Rand) { wait = gap(rnd, max(now, 1e-3)) })
		// The rate changes as people connect: a gap past posterLook is
		// drawn anew after it, which the exponential gap allows.
		if wait > posterLook {
			sleep(ctx, posterLook)
			continue
		}
		sleep(ctx, wait)
		if p := r.someone(); p != nil && ctx.Err() == nil {
			go act(ctx, p)
		}
	}
}

func (r *runner) post(ctx context.Context, p *person) {
	var kind postKind
	r.chance.with(func(rnd *rand.Rand) { kind = choosePost(rnd, r.cfg.Large, r.cfg.Replies) })
	p.post(ctx, kind, r.posts.Add(1))
}

func (r *runner) react(ctx context.Context, p *person) {
	p.react(ctx, r.chance.below(r.cfg.Large))
}

// dropper closes a random connection every DropEvery, which its person
// opens again.
func (r *runner) dropper(ctx context.Context) {
	if r.cfg.DropEvery == 0 {
		return
	}
	t := time.NewTicker(r.cfg.DropEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if p := r.someone(); p != nil && p.drop() {
				r.rec.Event("connection closed by the load test")
			}
		}
	}
}

// forgetting drops the posts whose lag no longer counts.
func (r *runner) forgetting(ctx context.Context) {
	t := time.NewTicker(forgetAfter)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			r.lags.forget(now.Add(-forgetAfter))
		}
	}
}

// Run sets up the people and runs cfg's mode, reporting to out.
func Run(ctx context.Context, cfg Config, out io.Writer) error {
	pool, err := authorities(cfg.CAFile)
	if err != nil {
		return err
	}
	c := &client{http: apiClient(pool), origin: cfg.URL}
	st, rp, err := setup(ctx, cfg, c, out)
	if err != nil {
		return fmt.Errorf("setup: %w", err)
	}
	obs := newObserver(cfg.Compose, out)
	if err := seedHistory(ctx, cfg, c, st, out); err != nil {
		return errors.Join(fmt.Errorf("history: %w", err), st.save())
	}
	obs.drained(ctx)
	// The run's rates count from here, not from the setup and the history.
	rec := NewRecorder(time.Now)
	c.rec = rec
	r := &runner{
		cfg: cfg, state: st, rp: rp, client: c, sockets: sockets(pool), rec: rec, lags: newLags(rec.Lag),
		chance: newChance(uint64(time.Now().UnixNano())), roots: &roots{by: map[string][]types.UUID{}}, out: out,
		obs: obs,
	}
	r.obs.begin(ctx)
	runCtx, stop := context.WithCancel(ctx)
	go r.poster(runCtx, cfg.Rate, r.post)
	go r.poster(runCtx, cfg.Rate*cfg.Reactions, r.react)
	go r.dropper(runCtx)
	go r.forgetting(runCtx)
	go r.obs.watch(runCtx)
	if cfg.Mode == ModeRamp {
		r.ramp(runCtx)
	} else {
		r.soak(runCtx)
	}
	stop()
	// The report of the whole run comes after Ctrl-C too.
	r.final(context.WithoutCancel(ctx))
	return st.save()
}
