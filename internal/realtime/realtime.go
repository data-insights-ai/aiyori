// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package realtime

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/outbox"
	kitcentrifuge "github.com/bds421/rho-kit/realtime/centrifuge/v2"
	"github.com/bds421/rho-kit/runtime/v2/concurrency"
	"github.com/bds421/rho-kit/security/v2/jwtutil"
	gocentrifuge "github.com/centrifugal/centrifuge"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

const (
	realtimeIssuer   = "aiyori"
	realtimeAudience = "aiyori-realtime"
	// Lifetime is how long a connection token lasts; the browser
	// refreshes it on the open connection before it ends.
	Lifetime = 10 * time.Minute
	// Path is where the WebSocket is served, under the API's base.
	Path = "/api/v1/realtime/connection"
	// ChannelsClaim carries the channels of a key limited to channels
	// (ADR 0009), comma-separated; a token without it reaches what its account
	// reaches.
	ChannelsClaim = "channels"
	// keyClaim names the API key a token was issued to, so a connection of
	// a revoked key is refused when it reconnects.
	keyClaim = "key"
	// sessionClaim names the browser session a token was issued to, so a
	// connection of an ended session is refused when it reconnects.
	sessionClaim = "session"
)

var errNotSubscribable = errors.New("realtime: not allowed to subscribe")

// ClassifyChannel bounds the metric labels to the kinds of channel.
func ClassifyChannel(channel string) string {
	kind, _, _ := strings.Cut(channel, ":")
	switch kind {
	case "user", "channel", "head", chat.PublicChannels, identity.DirectoryTopic, identity.ServerTopic, identity.AdminsTopic:
		return kind
	}
	return "other"
}

// newRealtimeNode builds the node: tokens verified, subscriptions checked,
// no client publications. serve gives Redis as broker; tests give nil and
// get Centrifuge's in-memory one.
func newRealtimeNode(
	logger *slog.Logger, verifier *jwtutil.Provider, rule readers, backend kitcentrifuge.BackendFactory, extra ...kitcentrifuge.Option,
) (*kitcentrifuge.Node, error) {
	opts := []kitcentrifuge.Option{
		kitcentrifuge.WithLogger(logger),
		kitcentrifuge.WithJWTAuth(verifier),
		kitcentrifuge.WithVerifiedConnectPolicy(rule.connectPolicy),
		kitcentrifuge.WithVerifiedRefreshPolicy(rule.refreshPolicy),
		kitcentrifuge.WithSubscribeAuthorizer(rule.subscribeRule),
		kitcentrifuge.WithPublishAuthorizer(func(context.Context, kitcentrifuge.ChannelAuthEvent) error { return errNotSubscribable }),
		kitcentrifuge.WithChannelClassifier(ClassifyChannel),
		kitcentrifuge.WithConnectRatePerUser(ConnectRatePerUser, ConnectBurstPerUser), kitcentrifuge.WithConnectRate(ConnectRate, ConnectBurst),
	}
	if backend != nil {
		opts = append(opts, kitcentrifuge.WithBackend(backend))
	}
	return kitcentrifuge.NewNode(append(opts, extra...)...)
}

// Server is the realtime part of serve: the node and its token
// signer, built before the router so that a bad key fails the start, and
// the services its subscribe check asks, set once the router has them.
type Server struct {
	Node       *kitcentrifuge.Node
	Tokens     Tokens
	Identities *identity.Service
	Chats      *chat.Service
	Presence   *presence.Service
	// Heads lists the conversations whose head topic a connection follows
	// (changes.Service.HeadTopics), set once the router has chat's parts.
	Heads func(ctx context.Context, userID uuid.UUID, reach []uuid.UUID) ([]uuid.UUID, error)
	// coalesced are the head topics of large conversations (PublishHead).
	coalesced *kitcentrifuge.Coalescer
	// rule is what the connection policies ask (readers).
	rule readers
	// open are this replica's connections of every kind (FollowHead).
	open *openConnections
	// Subscribes is the account's allowance of subscribes (SubscribeLimiter).
	Subscribes Limiter
	logger     *slog.Logger
	// conns are this replica's connections, for presence (presence.go).
	conns *liveConnections
	// slots are the connections each credential holds here (realtimelimits.go).
	slots *slots
	// States carries state batches and watch lists between replicas
	// (watching.go), set before Run; replica names this one's channel and
	// watching holds its connections' watch lists.
	States   StatesBus
	replica  string
	watching *watching
	// drained is closed once Run ended the connections (reconnecting.go).
	drained chan struct{}
	// besides bound the work the node's observers start (beside.go).
	besides *concurrency.KeyedSlots[string]
}

// Settings configure NewServer.
type Settings struct {
	SigningKey []byte
	// Backend is Redis in serve; nil gives Centrifuge's in-memory broker.
	Backend kitcentrifuge.BackendFactory
	// PublicOrigin is the only origin whose pages may open the WebSocket.
	PublicOrigin string
	// Lifetime is how long a token lasts: Lifetime in serve,
	// shorter in tests.
	Lifetime time.Duration
}

// NewServer builds the realtime part of serve.
func NewServer(ctx context.Context, logger *slog.Logger, s Settings) (*Server, error) {
	keys, err := kitcentrifuge.NewConnectionTokens(ctx, kitcentrifuge.TokenConfig{
		SigningKeyPEM: s.SigningKey, Issuer: realtimeIssuer, Audience: realtimeAudience, Lifetime: s.Lifetime,
		StringClaims: []string{ChannelsClaim, keyClaim, sessionClaim},
	})
	if err != nil {
		return nil, fmt.Errorf("realtime signing key: %w", err)
	}
	rt := &Server{
		Tokens: Tokens{signer: keys.Signer, Now: time.Now, lifetime: s.Lifetime}, logger: logger,
		conns: &liveConnections{conns: map[string]presence.Connection{}, missed: map[string]presence.Connection{}}, slots: newSlots(),
		replica: uuid.NewV7().String(), watching: newWatching(), drained: make(chan struct{}), besides: newBesideSlots(),
	}
	rule := readers{
		active: func(ctx context.Context, ids []uuid.UUID) error { return rt.Identities.Active(ctx, ids) },
		admit: func(ctx context.Context, user, key, session uuid.UUID) (bool, error) {
			return rt.Identities.Admit(ctx, user, key, session)
		},
		readable: func(ctx context.Context, user, channel uuid.UUID) error { return rt.Chats.Readable(ctx, user, channel) },
		heads: func(ctx context.Context, user uuid.UUID, reach []uuid.UUID) ([]uuid.UUID, error) {
			if rt.Heads == nil {
				return nil, nil
			}
			return rt.Heads(ctx, user, reach)
		},
		guests:  func(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) { return rt.Identities.Guests(ctx, ids) },
		budget:  rt.budget,
		overrun: rt.overrun,
		slots:   rt.slots,
		regrant: rt.regrant,
	}
	rt.rule = rule
	if rt.Node, err = newRealtimeNode(logger, keys.Verifier, rule, s.Backend,
		append(append(rt.presenceOptions(), recoveryOptions()...), kitcentrifuge.WithAllowedOrigins(s.PublicOrigin))...); err != nil {
		return nil, fmt.Errorf("realtime node: %w", err)
	}
	rt.open = &openConnections{byUser: map[string]map[string]kitcentrifuge.Connection{}}
	rt.Node.Underlying().OnNotification(rt.notified)
	rt.coalesced = kitcentrifuge.NewCoalescer(KitNode{Node: rt.Node}.Publish, HeadInterval,
		kitcentrifuge.WithCoalescerErrorHandler(func(_ string, err error) {
			// A later change, or the client's sync, says how the conversation stands.
			logger.LogAttrs(ctx, slog.LevelWarn, "tell a large conversation's members", slog.Any("error", err))
		}))
	return rt, nil
}

// Run starts the node, the relay, the presence renewal and the replicas'
// state channels under the app's lifecycle; they stop when it ends.
func (rt *Server) Run(background func(string, func(context.Context) error), relay *outbox.Relay) {
	// Stopping: the connections end spread over DrainPeriod while the relay
	// stops, so nothing more is told (AwaitDrain holds the components' stop
	// until then); then what waits for the end of its interval goes out;
	// then the node.
	relayed := make(chan struct{})
	background("realtime-node", func(ctx context.Context) error {
		err := errors.Join(rt.Node.Start(ctx), rt.drain(ctx))
		stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		select {
		case <-relayed:
		case <-stop.Done():
		}
		return errors.Join(err, rt.coalesced.Close(), rt.Node.Stop(stop))
	})
	background("outbox-relay", func(ctx context.Context) error {
		defer close(relayed)
		if !rt.awaitStart(ctx) {
			return nil
		}
		err := relay.Start(ctx)
		stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		return errors.Join(err, relay.Stop(stop))
	})
	background("presence", rt.keepPresence)
	background("presence-states", rt.ListenStates)
}

// awaitStart waits until the node runs; it returns false when ctx ended
// first. Before that the node still has the in-memory broker it was built
// with: what is published there counts as sent and reaches nobody. The node
// only answers whether it is ready, so this asks it, until
// https://github.com/bds421/rho-kit/issues/186 gives a signal.
func (rt *Server) awaitStart(ctx context.Context) bool {
	ask := time.NewTicker(5 * time.Millisecond)
	defer ask.Stop()
	for !rt.Node.Ready() {
		select {
		case <-ctx.Done():
			return false
		case <-ask.C:
		}
	}
	return true
}

// Disconnect ends every realtime connection of a disabled account on all
// nodes (through the Redis broker), without reconnecting. If it fails, the
// connection ends at its next token refresh (refreshPolicy), within
// Lifetime.
func (rt *Server) Disconnect(ctx context.Context, userID uuid.UUID) {
	err := rt.Node.Underlying().Disconnect(userID.String(), gocentrifuge.WithCustomDisconnect(gocentrifuge.DisconnectForceNoReconnect))
	if err != nil {
		rt.logger.LogAttrs(ctx, slog.LevelError, "end realtime connections of a disabled account",
			slog.String("user", userID.String()), slog.Any("error", err))
	}
}

// Routes are the token signer and the WebSocket, which serves only pages
// of the public origin (NewServer).
func (rt *Server) Routes() Routes {
	return Routes{Tokens: rt.Tokens, Websocket: rt.Node.WebsocketHandler()}
}

// Reconnect ends the realtime connections of an account on all nodes and
// lets them reconnect, after one of its keys was revoked or sessions ended:
// its other connections come back, those of the revoked key or ended
// session are refused (connectPolicy). If it fails, such a connection ends
// at its next token refresh (refreshPolicy), within Lifetime.
func (rt *Server) Reconnect(ctx context.Context, userID uuid.UUID) {
	err := rt.Node.Underlying().Disconnect(userID.String(), gocentrifuge.WithCustomDisconnect(gocentrifuge.DisconnectForceReconnect))
	if err != nil {
		rt.logger.LogAttrs(ctx, slog.LevelError, "reconnect the realtime connections of an account",
			slog.String("user", userID.String()), slog.Any("error", err))
	}
}

// Routes is what routes needs of realtime: the token signer and
// the WebSocket handler.
type Routes struct {
	Tokens    Tokens
	Websocket http.Handler
}
