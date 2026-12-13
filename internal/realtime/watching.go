// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package realtime

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"
	"uuid"

	kitcentrifuge "github.com/bds421/rho-kit/realtime/centrifuge/v2"

	"github.com/data-insights-ai/aiyori/internal/chat/presence"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Presence states between replicas (ADR 0032): every replica sends the
// states that changed where it noticed them, once a second, on a Redis
// channel of its own (States), and every replica hears all of them and
// tells the connections it holds that watch one of those people. A
// browser names whom it watches with watchPresence, which any replica
// may answer: the one that holds the connection sets the list, another
// sends it on its channel for the holder to take.

// StatesBus is where the replicas' state batches and watch lists go:
// internal/chat/redis.States in serve.
type StatesBus interface {
	Publish(ctx context.Context, replica string, payload []byte) error
	Listen(ctx context.Context, handle func(payload []byte)) error
}

// busMessage is what goes on a replica's channel: a batch of states or a
// watch list for the replica holding its connection.
type busMessage struct {
	States []presence.State `json:"states,omitzero"`
	Watch  *presence.Watch  `json:"watch,omitzero"`
}

// statesMessage is what a connection is sent: the states of the people it
// watches that changed, as listPresence answers them (api/core.yaml
// Presence), not a publication on a topic.
type statesMessage struct {
	Type   string      `json:"type"`
	States []stateJSON `json:"states"`
}

type stateJSON struct {
	UserID       uuid.UUID   `json:"userId"`
	State        string      `json:"state,omitzero"`
	Status       *statusJSON `json:"status,omitzero"`
	DoNotDisturb bool        `json:"doNotDisturb"`
}

type statusJSON struct {
	UserID uuid.UUID  `json:"userId"`
	Emoji  string     `json:"emoji"`
	Text   string     `json:"text"`
	Until  *time.Time `json:"until,omitzero"`
}

// StatesMessage is the type of statesMessage, as the web app knows it.
const StatesMessage = "presence.states"

func toJSON(v presence.View) stateJSON {
	out := stateJSON{UserID: v.UserID, State: string(v.Presence), DoNotDisturb: v.DoNotDisturb}
	if st := v.Status; st != nil {
		out.Status = &statusJSON{UserID: st.UserID, Emoji: st.Emoji, Text: st.Text, Until: st.Until}
	}
	return out
}

// sender is the part of a connection a watch list uses.
type sender interface {
	ID() string
	Send(data []byte) error
}

// watcher is one connection's watch list: what its account may see of
// each person it shows. gen tells one list from the next of the same
// connection (swap).
type watcher struct {
	conn   sender
	viewer uuid.UUID
	grants map[uuid.UUID]presence.Grant
	gen    uint64
}

// watching are the watch lists of this replica's connections, by
// connection and by person watched.
type watching struct {
	mu       sync.Mutex
	byConn   map[string]*watcher
	byPerson map[uuid.UUID]map[string]*watcher
	// open are the connections that may hold a list: from their connect
	// to their disconnect (forget), so a list read or sent while one
	// ended is not kept for it.
	open map[string]bool
	gen  uint64
}

func newWatching() *watching {
	return &watching{byConn: map[string]*watcher{}, byPerson: map[uuid.UUID]map[string]*watcher{}, open: map[string]bool{}}
}

// connected opens connection id to watch lists, as it connects.
func (w *watching) connected(id string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.open[id] = true
}

// set replaces the watch list of c while c is open; false when c ended.
func (w *watching) set(c sender, viewer uuid.UUID, grants []presence.Grant) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.open[c.ID()] {
		return false
	}
	w.replaceLocked(c, viewer, grants)
	return true
}

// swap replaces the list of connection id only while it is still the list
// of generation gen: a list named or a disconnect since that was read
// wins over a list made from it (regrant).
func (w *watching) swap(id string, gen uint64, grants []presence.Grant) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := w.byConn[id]
	if n == nil || n.gen != gen || !w.open[id] {
		return false
	}
	w.replaceLocked(n.conn, n.viewer, grants)
	return true
}

func (w *watching) replaceLocked(c sender, viewer uuid.UUID, grants []presence.Grant) {
	w.forgetLocked(c.ID())
	if len(grants) == 0 {
		return
	}
	w.gen++
	n := &watcher{conn: c, viewer: viewer, grants: make(map[uuid.UUID]presence.Grant, len(grants)), gen: w.gen}
	for _, g := range grants {
		n.grants[g.UserID] = g
		if w.byPerson[g.UserID] == nil {
			w.byPerson[g.UserID] = map[string]*watcher{}
		}
		w.byPerson[g.UserID][c.ID()] = n
	}
	w.byConn[c.ID()] = n
}

// forget drops the watch list of a connection that ended and closes it to
// new ones.
func (w *watching) forget(id string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.open, id)
	w.forgetLocked(id)
}

func (w *watching) forgetLocked(id string) {
	old := w.byConn[id]
	if old == nil {
		return
	}
	delete(w.byConn, id)
	for person := range old.grants {
		delete(w.byPerson[person], id)
		if len(w.byPerson[person]) == 0 {
			delete(w.byPerson, person)
		}
	}
}

// listOf is the watch list of a connection: who it watches, and the
// list's generation for swap.
func (w *watching) listOf(id string) (viewer uuid.UUID, people []uuid.UUID, gen uint64, ok bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := w.byConn[id]
	if n == nil {
		return uuid.UUID{}, nil, 0, false
	}
	for person := range n.grants {
		people = append(people, person)
	}
	return n.viewer, people, n.gen, true
}

// views sorts a batch by the connections that watch someone in it: what
// each connection sees of them.
func (w *watching) views(states []presence.State) map[*watcher][]presence.View {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := map[*watcher][]presence.View{}
	for _, st := range states {
		for _, n := range w.byPerson[st.UserID] {
			out[n] = append(out[n], st.Seen(n.viewer, n.grants[st.UserID]))
		}
	}
	return out
}

// Broadcast implements presence.Broadcaster: on this replica's channel.
func (rt *Server) Broadcast(ctx context.Context, states []presence.State) error {
	return rt.sendBus(ctx, busMessage{States: states})
}

// Watch implements presence.Watchers: a connection of this replica takes
// its list at once, one of another goes to that replica on this one's
// channel. Every replica hears its own channel too, so a connection that
// registers here just after the request looked takes the list from there.
func (rt *Server) Watch(ctx context.Context, w presence.Watch) error {
	if c, ok := rt.open.find(w.Viewer.String(), w.Connection); ok {
		rt.take(c, w)
		return nil
	}
	return rt.sendBus(ctx, busMessage{Watch: &w})
}

// take gives c the watch list w when it is within c's reach.
func (rt *Server) take(c kitcentrifuge.Connection, w presence.Watch) {
	if withinReach(reachOf(c.Context()), w) {
		rt.watching.set(c, w.Viewer, w.People)
	}
}

// withinReach reports whether w's grants were read within what a
// connection of reach may see: a key limited to channels takes only
// grants read for a limited caller within them, so a session of the
// account cannot widen what the key's connection hears. It reads
// w.Reach.Limited, never whether the channels are nil, which a trip over
// the bus does not keep.
func withinReach(reach identity.Principal, w presence.Watch) bool {
	if !reach.Limited() {
		return true
	}
	return w.Reach.Limited && !slices.ContainsFunc(w.Reach.Channels, func(id uuid.UUID) bool { return !reach.Reaches(id) })
}

func (rt *Server) sendBus(ctx context.Context, m busMessage) error {
	if rt.States == nil {
		return nil
	}
	payload, err := json.Marshal(m)
	if err != nil {
		return fmt.Errorf("encode states: %w", err)
	}
	return rt.States.Publish(ctx, rt.replica, payload)
}

// heard takes what a replica sent: a watch list of a connection held
// here, or a batch of states, which it tells the connections that watch
// someone in it, one message per connection.
func (rt *Server) heard(payload []byte) {
	var m busMessage
	if err := json.Unmarshal(payload, &m); err != nil {
		// Another release's format, during a deploy: its next batch repairs it.
		rt.logger.LogAttrs(context.Background(), slog.LevelDebug, "presence: unreadable states", slog.Any("error", err))
		return
	}
	if w := m.Watch; w != nil {
		if c, ok := rt.open.find(w.Viewer.String(), w.Connection); ok {
			rt.take(c, *w)
		}
	}
	for n, views := range rt.watching.views(m.States) {
		msg := statesMessage{Type: StatesMessage, States: make([]stateJSON, len(views))}
		for i, v := range views {
			msg.States[i] = toJSON(v)
		}
		data, err := json.Marshal(msg)
		if err == nil {
			// A connection that ended meanwhile refuses it: nothing to tell.
			_ = n.conn.Send(data)
		}
	}
}

// regrant reads again what a connection's account may see of the people
// it watches, at a token refresh: someone it no longer shares a
// conversation with stops showing their presence no later than a token.
func (rt *Server) regrant(ctx context.Context, c kitcentrifuge.Connection) {
	if rt.Presence == nil {
		return
	}
	reach := presence.ReachOf(reachOf(c.Context()))
	rt.regrantList(ctx, c.ID(), func(ctx context.Context, viewer uuid.UUID, people []uuid.UUID) ([]presence.Grant, error) {
		guests, err := rt.Identities.Guests(ctx, []uuid.UUID{viewer})
		if err != nil {
			return nil, err
		}
		return rt.Presence.Grants(ctx, viewer, len(guests) > 0, reach, people)
	})
}

// regrantList reads the grants of connection id's list again with read
// and puts them in place of the list read, compare-and-swap: a list the
// browser named meanwhile, or the connection's end, wins over grants
// read for the list before.
func (rt *Server) regrantList(ctx context.Context, id string, read func(ctx context.Context, viewer uuid.UUID, people []uuid.UUID) ([]presence.Grant, error)) {
	ctx, cancel := context.WithTimeout(ctx, presenceTimeout)
	defer cancel()
	viewer, people, gen, ok := rt.watching.listOf(id)
	if !ok {
		return
	}
	grants, err := read(ctx, viewer, people)
	if err != nil {
		rt.logger.LogAttrs(ctx, slog.LevelWarn, "presence: read a watch list's grants again", slog.Any("error", err))
		return
	}
	rt.watching.swap(id, gen, grants)
}

// ListenStates hears the replicas' channels until ctx ends (Run starts
// it); should Redis
// refuse the subscription it tries again after a second.
func (rt *Server) ListenStates(ctx context.Context) error {
	if rt.States == nil {
		return nil
	}
	for {
		err := rt.States.Listen(ctx, rt.heard)
		if ctx.Err() != nil {
			return nil
		}
		rt.logger.LogAttrs(ctx, slog.LevelWarn, "presence: listen to states", slog.Any("error", err))
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Second):
		}
	}
}
