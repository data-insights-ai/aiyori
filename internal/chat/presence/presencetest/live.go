// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package presencetest has in-memory fakes of the presence part's ports
// Live and Publisher.
package presencetest

import (
	"context"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
)

// Live is an in-memory presence.Live. Allow reads the time from now,
// as the service does, so tests move it instead of waiting.
type Live struct {
	mu     sync.Mutex
	now    func() time.Time
	conns  map[presence.Connection]time.Time
	active map[uuid.UUID]time.Time
	attend map[uuid.UUID]time.Time
	allows map[string]time.Time
}

// NewLive returns an empty Live on the clock now.
func NewLive(now func() time.Time) *Live {
	return &Live{
		now: now, conns: map[presence.Connection]time.Time{},
		active: map[uuid.UUID]time.Time{}, attend: map[uuid.UUID]time.Time{}, allows: map[string]time.Time{},
	}
}

func (p *Live) connected(userID uuid.UUID, now time.Time) bool {
	for c, until := range p.conns {
		if c.UserID == userID && until.After(now) {
			return true
		}
	}
	return false
}

// Connect implements presence.Live.
func (p *Live) Connect(_ context.Context, c presence.Connection, now, until time.Time) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	first := !p.connected(c.UserID, now)
	p.conns[c] = until
	return first, nil
}

// Renew implements presence.Live.
func (p *Live) Renew(_ context.Context, conns []presence.Connection, until time.Time) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range conns {
		if _, ok := p.conns[c]; ok {
			p.conns[c] = until
		}
	}
	return nil
}

// Disconnect implements presence.Live.
func (p *Live) Disconnect(_ context.Context, c presence.Connection, now time.Time) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.conns[c]; !ok {
		return false, nil
	}
	delete(p.conns, c)
	return !p.connected(c.UserID, now), nil
}

// Touch implements presence.Live.
func (p *Live) Touch(_ context.Context, userID uuid.UUID, now, until time.Time) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	end, ok := p.active[userID]
	was := ok && end.After(now)
	p.active[userID] = until
	return !was, nil
}

// Attend implements presence.Live.
func (p *Live) Attend(_ context.Context, userID uuid.UUID, now, until time.Time) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !until.After(now) {
		delete(p.attend, userID)
		return nil
	}
	p.attend[userID] = until
	return nil
}

// Sweep implements presence.Live.
func (p *Live) Sweep(_ context.Context, now time.Time) (offline, idle []uuid.UUID, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for c, until := range p.conns {
		if !until.After(now) {
			delete(p.conns, c)
			if !p.connected(c.UserID, now) && !slices.Contains(offline, c.UserID) {
				offline = append(offline, c.UserID)
			}
		}
	}
	for id, until := range p.active {
		if !until.After(now) {
			delete(p.active, id)
			idle = append(idle, id)
		}
	}
	return offline, idle, nil
}

// Liveness implements presence.Live.
func (p *Live) Liveness(_ context.Context, ids []uuid.UUID, now time.Time) (map[uuid.UUID]presence.Liveness, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make(map[uuid.UUID]presence.Liveness, len(ids))
	for _, id := range ids {
		until, ok := p.active[id]
		attend, attending := p.attend[id]
		out[id] = presence.Liveness{Connected: p.connected(id, now), Active: ok && until.After(now), Attending: attending && attend.After(now)}
	}
	return out, nil
}

// Allow implements presence.Live.
func (p *Live) Allow(_ context.Context, key string, window time.Duration) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	if until, ok := p.allows[key]; ok && until.After(now) {
		return false, nil
	}
	p.allows[key] = now.Add(window)
	return true, nil
}

// Publisher is an in-memory presence.Publisher that keeps what it was given.
type Publisher struct {
	mu     sync.Mutex
	events []chat.Event
	sent   []Sent
}

// Sent is a module's own event the Publisher was given.
type Sent struct {
	Topic   string
	Payload string
}

// Publish implements presence.Publisher.
func (p *Publisher) Publish(_ context.Context, e chat.Event) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.events = append(p.events, e)
	return nil
}

// Send implements presence.Publisher.
func (p *Publisher) Send(_ context.Context, topic string, payload []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sent = append(p.sent, Sent{topic, string(payload)})
	return nil
}

// Sent returns the modules' events and forgets them.
func (p *Publisher) Sent() []Sent {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := p.sent
	p.sent = nil
	return out
}

// Events returns the published events and forgets them.
func (p *Publisher) Events() []chat.Event {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := p.events
	p.events = nil
	return out
}
