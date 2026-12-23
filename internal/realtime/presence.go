// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package realtime

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/outbox"
	kitcentrifuge "github.com/bds421/rho-kit/realtime/centrifuge/v2"
	gocentrifuge "github.com/centrifugal/centrifuge"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Presence comes from the realtime connections this replica holds: the
// node tells of each one accepted and ended, and every presenceRenewal the
// replica renews its own in Redis (internal/chat/redis) and sweeps what
// ended, so a replica that died stops counting within a connection's TTL.
// Centrifuge's own presence is per subscription and rho-kit's node has no
// option to enable it, and it knows nothing of activity; a presence of our
// own, keyed by account, answers "who is online" in one look.
//
// Every presenceFlush the replica sends the states of the people whose
// state changed here as one batch (watching.go), with a budget of its own
// so a slow sweep does not eat it.
const (
	presenceRenewal = presence.DefaultConnectionTTL / 3
	presenceFlush   = time.Second
	presenceTimeout = 5 * time.Second
)

// LivePublisher sends typing on the node at once, past the outbox.
type LivePublisher struct{ Node publishing }

// Publish implements presence.Publisher.
func (p LivePublisher) Publish(_ context.Context, e chat.Event) error {
	payload, err := e.Payload()
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	return p.Node.PublishLive(e.Topic, payload)
}

// Send implements presence.Publisher.
func (p LivePublisher) Send(_ context.Context, topic string, payload []byte) error {
	return p.Node.PublishLive(topic, payload)
}

// liveConnections are the realtime connections of this replica, and
// those whose connect the presence missed (miss).
type liveConnections struct {
	mu     sync.Mutex
	conns  map[string]presence.Connection
	missed map[string]presence.Connection
}

func (l *liveConnections) add(c presence.Connection) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.conns[c.ID] = c
}

func (l *liveConnections) remove(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.conns, id)
}

func (l *liveConnections) all() []presence.Connection {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Collect(maps.Values(l.conns))
}

// miss notes a connection whose connect the presence did not record or
// tell: the renewal keeps it in Redis but tells nobody, so others could
// see the person offline. The next renewal tells it again (unmissed).
func (l *liveConnections) miss(c presence.Connection) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.missed[c.ID] = c
}

// unmissed takes the missed connections that are still open.
func (l *liveConnections) unmissed() []presence.Connection {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []presence.Connection
	for id, c := range l.missed {
		if _, open := l.conns[id]; open {
			out = append(out, c)
		}
	}
	clear(l.missed)
	return out
}

// presenceOptions make the node report its connections to chat. The
// observers run on the node's connection path, so the Redis work runs
// beside it (beside.go). A connection that ends at once may be forgotten
// before it is recorded; it is no longer renewed, so the sweep ends it
// within presence.DefaultConnectionTTL.
func (rt *Server) presenceOptions() []kitcentrifuge.Option {
	return []kitcentrifuge.Option{
		kitcentrifuge.WithConnectObserver(func(c kitcentrifuge.Connection) {
			// Open to watch lists first: a list that finds the connection in
			// open must be kept.
			rt.watching.connected(c.ID())
			rt.open.add(c)
			// The connection is registered now, with the head topics its
			// connect policy read: one the person was removed from since
			// then got no unsubscribe, so it is ended here.
			if rt.Heads != nil {
				rt.beside("trim heads", c.UserID(), func(ctx context.Context) { trimHeads(c, rt.rule.headsRead(ctx, c)) }, nil)
			}
			conn, ok := connectionOf(c)
			if !ok {
				return
			}
			rt.conns.add(conn)
			missed := func() { rt.conns.miss(conn) }
			rt.beside("presence", conn.UserID.String(), func(ctx context.Context) {
				if !rt.tellPresence(ctx, "connected", conn, func(ctx context.Context, p *presence.Service) error { return p.Connected(ctx, conn) }) {
					missed()
				}
			}, missed)
		}),
		kitcentrifuge.WithDisconnectObserver(func(c kitcentrifuge.Connection, _ gocentrifuge.DisconnectEvent) {
			rt.open.remove(c)
			rt.watching.forget(c.ID())
			rt.released(c)
			conn, ok := connectionOf(c)
			if !ok {
				return
			}
			rt.conns.remove(conn.ID)
			rt.beside("presence", conn.UserID.String(), func(ctx context.Context) {
				rt.tellPresence(ctx, "disconnected", conn, func(ctx context.Context, p *presence.Service) error { return p.Disconnected(ctx, conn) })
			}, nil)
		}),
	}
}

// connectionOf is the presence of a connection, false for none: a key's
// connection (a script, an assistant) keeps nobody online.
func connectionOf(c kitcentrifuge.Connection) (presence.Connection, bool) {
	if keyConnection(c.Context()) {
		return presence.Connection{}, false
	}
	user, err := uuid.Parse(c.UserID())
	return presence.Connection{UserID: user, ID: c.ID()}, err == nil
}

// tellPresence runs fn and logs its failure; ok is false for one.
func (rt *Server) tellPresence(ctx context.Context, what string, c presence.Connection, fn func(context.Context, *presence.Service) error) (ok bool) {
	if rt.Presence == nil { // the node runs only once the router has chat
		return true
	}
	if err := fn(ctx, rt.Presence); err != nil {
		rt.logger.LogAttrs(ctx, slog.LevelWarn, "presence: "+what, slog.String("user", c.UserID.String()), slog.Any("error", err))
		return false
	}
	return true
}

// keepPresence renews this replica's connections, sweeps ended ones and
// the connection slots no connection holds, and sends the states that
// changed, until ctx ends.
func (rt *Server) keepPresence(ctx context.Context) error {
	renewal := time.NewTicker(presenceRenewal)
	defer renewal.Stop()
	flush := time.NewTicker(presenceFlush)
	defer flush.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-renewal.C:
			rt.slots.sweep(rt.live, time.Now().Add(-presenceRenewal))
			rt.presenceStep(ctx, "renew and sweep", func(ctx context.Context) error { return rt.Presence.KeepPresence(ctx, rt.conns.all()) })
			rt.presenceStep(ctx, "connected again", rt.connectAgain)
		case <-flush.C:
			rt.presenceStep(ctx, "flush", rt.Presence.FlushStates)
		}
	}
}

// connectAgain tells the connects the presence missed; those it does not
// reach wait for the next renewal.
func (rt *Server) connectAgain(ctx context.Context) error {
	missed := rt.conns.unmissed()
	for i, c := range missed {
		if err := rt.Presence.Connected(ctx, c); err != nil {
			for _, later := range missed[i:] {
				rt.conns.miss(later)
			}
			return err
		}
	}
	return nil
}

// presenceStep runs one step with its own budget and logs its failure.
func (rt *Server) presenceStep(ctx context.Context, what string, step func(context.Context) error) {
	ctx, cancel := context.WithTimeout(ctx, presenceTimeout)
	defer cancel()
	if err := step(ctx); err != nil {
		rt.logger.LogAttrs(ctx, slog.LevelWarn, "presence: "+what, slog.Any("error", err))
	}
}

// presenceNews queues the person whose status or do not disturb changed:
// their watchers hear their state with the next batch.
func (p Publisher) presenceNews(e outbox.Entry) error {
	if p.PresenceChanged == nil || e.MessageType != string(chat.StatusChanged) && e.MessageType != string(notify.AvailabilityChanged) {
		return nil
	}
	id, err := userOf(e)
	if err != nil {
		return err
	}
	p.PresenceChanged(id)
	return nil
}
