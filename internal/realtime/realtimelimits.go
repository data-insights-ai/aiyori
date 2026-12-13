// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package realtime

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"
	"uuid"

	kitcentrifuge "github.com/bds421/rho-kit/realtime/centrifuge/v2"
	gocentrifuge "github.com/centrifugal/centrifuge"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// The WebSocket's limits beside the request limit its upgrade counts
// against (its person's, key's or address's, limits/ratelimits.go), each per
// credential (a browser session or an API key, credential), so that one
// of an account's keys, leaked or busy, cannot use up what its browser
// sessions need. Every subscribe asks identity and chat, so a credential's
// subscribes draw on SubscribeRate a minute, for all replicas
// (SubscribeLimiter, in Redis): a browser tab subscribes to every
// conversation of its account (128 at most), so ten tabs coming back
// after a restart fit. A credential holds at most MaxConnections on a
// replica, a browser's tabs.
const (
	SubscribeLimiter = "realtime-subscribes"
	SubscribeRate    = 2000
	MaxConnections   = 20
)

// Limiter is the keyed limit SubscribeLimiter names (rho-kit's).
type Limiter interface {
	Allow(ctx context.Context, key string) (allowed bool, retryAfter time.Duration, err error)
}

// errOverBudget: the credential spent its subscribes of the window.
var errOverBudget = errors.New("realtime: too many subscribes")

// credential names what a connection's token was issued to: its API key,
// its browser session, or the account for a token that names neither.
func (b binding) credential(user string) string {
	switch {
	case b.viaKey():
		return "key:" + b.key.String()
	case b.session != (uuid.UUID{}):
		return "session:" + b.session.String()
	}
	return "user:" + user
}

// outOfReach reports a topic a key limited to channels never gets
// (topicRule): it is refused before the allowance, so such subscribes
// cost nothing shared.
func outOfReach(ctx context.Context, topic string) bool {
	reach := reachOf(ctx)
	if !reach.Limited() || topic == identity.DirectoryTopic {
		return false
	}
	kind, rest, _ := strings.Cut(topic, ":")
	id, err := uuid.Parse(rest)
	return kind != "channel" || err != nil || !reach.Reaches(id)
}

// spend takes one subscribe from the credential's allowance. Past it the
// connection ends as well (overrun): otherwise it could go on asking, each
// refusal still a call of the limiter and a log line.
func (r readers) spend(ctx context.Context, user uuid.UUID, client string) error {
	if r.budget == nil {
		return nil
	}
	err := r.budget(ctx, bindingFrom(ctx).credential(user.String()))
	if errors.Is(err, errOverBudget) && r.overrun != nil {
		r.overrun(user.String(), client)
	}
	if err != nil {
		return errNotSubscribable
	}
	return nil
}

// budget asks Subscribes for one subscribe of the credential; without a
// limiter (tests) there is no limit.
func (rt *Server) budget(ctx context.Context, credential string) error {
	if rt.Subscribes == nil {
		return nil
	}
	allowed, _, err := rt.Subscribes.Allow(ctx, credential)
	switch {
	case err != nil:
		return err
	case !allowed:
		return errOverBudget
	}
	return nil
}

// overrun ends one connection that spent its credential's subscribes, on
// whichever node holds it; the browser comes back after its backoff
// (3013 lets it reconnect). It runs beside the subscribe that asked, which
// the node is still answering.
func (rt *Server) overrun(user, client string) {
	go func() {
		err := rt.Node.Underlying().Disconnect(user, gocentrifuge.WithDisconnectClient(client),
			gocentrifuge.WithCustomDisconnect(gocentrifuge.DisconnectTooManyRequests))
		if err != nil {
			rt.logger.LogAttrs(context.Background(), slog.LevelWarn, "end a realtime connection past its subscribes",
				slog.String("user", user), slog.Any("error", err))
		}
	}()
}

// slots are the connections each credential holds on this replica, by
// client: connectPolicy reserves one under the lock before the connection
// counts in the node, so connects at the same moment cannot pass the cap
// together. The disconnect gives it back, as does a connect refused after
// the reservation; sweep frees one whose connect failed later in the node,
// which no disconnect reports.
type slots struct {
	mu   sync.Mutex
	held map[string]map[string]slot
}

// slot is a reserved connection: its account, for sweep, and when.
type slot struct {
	user string
	at   time.Time
}

func newSlots() *slots { return &slots{held: map[string]map[string]slot{}} }

// reserve takes a slot of the credential for client, false when it holds
// MaxConnections.
func (s *slots) reserve(user, credential, client string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	clients := s.held[credential]
	if len(clients) >= MaxConnections {
		return false
	}
	if clients == nil {
		clients = map[string]slot{}
		s.held[credential] = clients
	}
	clients[client] = slot{user: user, at: now}
	return true
}

// release gives client's slot back.
func (s *slots) release(credential, client string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.held[credential], client)
	if len(s.held[credential]) == 0 {
		delete(s.held, credential)
	}
}

// sweep frees the slots reserved before cutoff whose connection the node
// does not hold.
func (s *slots) sweep(live func(user, client string) bool, cutoff time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for credential, clients := range s.held {
		for client, sl := range clients {
			if sl.at.Before(cutoff) && !live(sl.user, client) {
				delete(clients, client)
			}
		}
		if len(clients) == 0 {
			delete(s.held, credential)
		}
	}
}

// live reports whether this replica's node holds the connection.
func (rt *Server) live(user, client string) bool {
	_, ok := rt.Node.Underlying().Hub().UserConnections(user)[client]
	return ok
}

// released gives an ended connection's slot back.
func (rt *Server) released(c kitcentrifuge.Connection) {
	rt.slots.release(bindingFrom(c.Context()).credential(c.UserID()), c.ID())
}
