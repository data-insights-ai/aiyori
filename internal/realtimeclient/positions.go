// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package realtimeclient

import "sync"

// Positions are where each recoverable topic's events stood when a
// connection last heard of them (epoch and offset), kept across
// connections: the next one asks the server for what came since, as the
// page's client does. Safe for concurrent use.
type Positions struct {
	mu   sync.Mutex
	held map[string]position
}

type position struct {
	epoch  string
	offset uint64
	server bool // subscribed by the server, recovered on connect
}

// NewPositions holds no position yet.
func NewPositions() *Positions { return &Positions{held: map[string]position{}} }

func (p *Positions) at(topic, epoch string, offset uint64, server bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if was, ok := p.held[topic]; ok && was.epoch == epoch && was.offset > offset {
		offset = was.offset // a publication heard before the reply
	}
	p.held[topic] = position{epoch: epoch, offset: offset, server: server}
}

func (p *Positions) moved(topic string, offset uint64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if was, ok := p.held[topic]; ok && offset > was.offset {
		was.offset = offset
		p.held[topic] = was
	}
}

// server is a connect's subs: each server-side topic held, to recover.
func (p *Positions) server() map[string]any {
	p.mu.Lock()
	defer p.mu.Unlock()
	subs := map[string]any{}
	for topic, at := range p.held {
		if at.server {
			subs[topic] = map[string]any{"recover": true, "epoch": at.epoch, "offset": at.offset}
		}
	}
	return subs
}

// subscribe is a subscribe's body for topic, recovering it if held.
func (p *Positions) subscribe(topic string) map[string]any {
	p.mu.Lock()
	defer p.mu.Unlock()
	at, ok := p.held[topic]
	if !ok {
		return map[string]any{"channel": topic}
	}
	return map[string]any{"channel": topic, "recover": true, "epoch": at.epoch, "offset": at.offset}
}
