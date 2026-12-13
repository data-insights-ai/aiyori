// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package loadtest

import (
	"context"
	"errors"
	"math/rand/v2"
	"net/http"
	"sync"
	"time"

	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/realtimeclient"
)

// A person's pace of what a browser does on its own: how many events it
// holds before it drops one, how soon its connection's token is renewed
// (of its lifetime), how long it waits before connecting again.
const (
	eventBuffer  = 256
	renewAt      = 0.8
	backoffFirst = 500 * time.Millisecond
	backoffMost  = 30 * time.Second
)

// person is one virtual person: a browser tab with the conversation list
// and the followed threads loaded, a conversation open, and a realtime
// connection.
type person struct {
	run  *runner
	i    int
	acct *account
	// team is its team's channel, open the conversation it reads, watch
	// the people whose presence it shows.
	team, open string
	watch      []types.UUID

	mu sync.Mutex
	// sock is the connection while it is open.
	sock *realtimeclient.Conn
	// list holds the conversations' heads (listMyChannels), threads the
	// followed threads' positions and newest replies (listMyThreads).
	list     map[string]api.Channel
	threads  map[string]api.FollowedThread
	cursor   string
	activity time.Time
	// latest is the newest message heard in the open conversation, marked
	// the newest marked read there.
	latest, marked string

	// follows holds syncs to one per window, reads the newest page of the
	// open conversation to one at once and then one per newestEvery.
	follows *windowed
	dues    dues
	at      *realtimeclient.Positions // where its topics stood, to recover
	seen    map[string]bool           // the topics subscribed before
	reads   *throttled

	wake   chan struct{}
	events chan realtimeclient.Push
}

func newPerson(r *runner, i int) *person {
	p := &person{
		run: r, i: i, acct: r.state.People[i], team: r.state.Teams[teamOf(i, r.cfg.Team)],
		wake: make(chan struct{}, 1), events: make(chan realtimeclient.Push, eventBuffer),
		at: realtimeclient.NewPositions(), seen: map[string]bool{},
	}
	p.follows = &windowed{clock: wallClock, length: costlyWindow, run: p.wakeFollower}
	p.open = p.team
	if readsCompany(i) {
		p.open = r.state.Company
	}
	for _, j := range watched(i, r.cfg.People, r.cfg.Team) {
		if id, err := uuid.Parse(r.state.People[j].ID); err == nil {
			p.watch = append(p.watch, types.UUID(id))
		}
	}
	return p
}

// live is the tab from its load until ctx ends: it checks the session,
// loads the lists, and keeps a connection open, connecting again after
// each drop.
func (p *person) live(ctx context.Context, loaded chan<- struct{}) error {
	p.reads = &throttled{clock: wallClock, every: newestEvery, run: func() { go p.readNewest(ctx) }}
	var once sync.Once
	defer once.Do(func() { close(loaded) })
	if err := p.run.client.signedIn(ctx, p.run.rp, p.acct); err != nil {
		return err
	}
	if err := errors.Join(p.loadList(ctx), p.loadThreads(ctx)); err != nil {
		return err
	}
	p.reads.ask() // the open conversation shows its newest page
	go p.follower(ctx)
	go p.hearer(ctx)
	wait := backoffFirst
	for ctx.Err() == nil {
		s, err := p.connect(ctx)
		once.Do(func() { close(loaded) })
		if err != nil {
			p.run.chance.with(func(r *rand.Rand) { wait = min(backoffMost, wait*2) + time.Duration(r.Int64N(int64(wait))) })
			sleep(ctx, wait)
			continue
		}
		wait = backoffFirst
		select {
		case <-s.Done():
			p.run.rec.Event("connection.lost")
		case <-ctx.Done():
			s.Close()
		}
		p.mu.Lock()
		p.sock = nil
		p.mu.Unlock()
	}
	return nil
}

// connect gets a token, opens the connection, subscribes to the open
// conversation and names the people it watches, as the page does on each
// connect; it renews the token before it expires.
func (p *person) connect(ctx context.Context) (*realtimeclient.Conn, error) {
	token, err := p.token(ctx)
	if err != nil {
		return nil, err
	}
	start := time.Now()
	s, res, err := dial(ctx, p.run.sockets, p.run.cfg.URL, p.acct.Session, token, p.at, p.hear)
	p.run.refused("realtimeConnect", time.Since(start), err)
	if err != nil {
		return nil, err
	}
	for topic, sub := range res.Subs {
		p.subscribed(topic, sub)
	}
	err = p.subscribe(ctx, s, "channel:"+p.open)
	if err == nil {
		watch := api.PresenceWatch{ConnectionId: res.Client, UserIds: p.watch}
		err = p.do(ctx, call{op: "watchPresence", method: http.MethodPut, path: "/presence/watched", body: watch})
	}
	if err != nil {
		s.Close()
		return nil, err
	}
	p.mu.Lock()
	p.sock = s
	p.mu.Unlock()
	if res.Expires && res.TTL > 0 {
		go p.renew(ctx, s, time.Duration(float64(res.TTL)*renewAt*float64(time.Second)))
	}
	return s, nil
}

// do makes a call in the person's session.
func (p *person) do(ctx context.Context, c call) error {
	c.session = p.acct.Session
	return p.run.client.do(ctx, c)
}

func (p *person) token(ctx context.Context) (string, error) {
	var t api.RealtimeToken
	err := p.do(ctx, call{op: "getRealtimeToken", method: http.MethodGet, path: "/realtime/token", out: &t})
	return t.Token, err
}

// renew refreshes the connection's token every after, while it is open.
func (p *person) renew(ctx context.Context, s *realtimeclient.Conn, after time.Duration) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.Done():
			return
		case <-time.After(after):
		}
		token, err := p.token(ctx)
		if err != nil {
			continue
		}
		start := time.Now()
		f, err := s.Call(ctx, "refresh", map[string]string{"token": token})
		p.run.refused("refreshToken", time.Since(start), err)
		if err == nil && f.Refresh != nil && f.Refresh.TTL > 0 {
			after = time.Duration(float64(f.Refresh.TTL) * renewAt * float64(time.Second))
		}
	}
}

// drop closes the connection as a lost network would.
func (p *person) drop() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sock == nil {
		return false
	}
	p.sock.Close()
	return true
}

// hear hands a push to the person's own goroutine; a person that falls
// that far behind drops it, as counted.
func (p *person) hear(m realtimeclient.Push) {
	select {
	case p.events <- m:
	default:
		p.run.rec.Event("event dropped: person behind")
	}
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
