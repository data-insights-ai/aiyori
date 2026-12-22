// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	kitpostgres "github.com/bds421/rho-kit/app/postgres/v2"
	kitapp "github.com/bds421/rho-kit/app/v2"
	"github.com/bds421/rho-kit/data/queue/riverqueue/v2"
	kitoutbox "github.com/bds421/rho-kit/infra/outbox/postgres/v2"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	rhooutbox "github.com/bds421/rho-kit/infra/v2/outbox"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/data-insights-ai/aiyori/internal/app/auditing"
	"github.com/data-insights-ai/aiyori/internal/app/migrations"
	"github.com/data-insights-ai/aiyori/internal/audit"
	chatpostgres "github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/notify/fanout"
	"github.com/data-insights-ai/aiyori/internal/outbox"
	"github.com/data-insights-ai/aiyori/internal/realtime"
)

// relayPublishes is how many entries the relay publishes at once, each of
// another key (outbox.PublishKey; what the admins are told, which carries no state, each its own). One at a time it fell behind as soon as
// PostgreSQL got busy: every entry is a few round trips, a member lookup
// and a job insert among them, and the relay waited for each in turn.
const relayPublishes = 4

// relayConns is the size of the relay's own pool: the connection that
// listens for the work role's commits, one that claims and marks entries,
// and two for each entry being published, whose modules' jobs and telling
// run at once (realtime.Publisher). The audit relay (auditRelay) shares
// the pool.
const relayConns = 2 + 2*relayPublishes + auditRelayConns

// relayPoolName names the relay's pool: the kit's module "postgres-relay",
// its health check and the instance on the pool metrics.
const relayPoolName = "relay"

// relayDatabase is the relay's pool: the requests' configuration at the
// relay's size, an alternate of the requests' pool, so the kit checks at
// start that both reach the same database as the same login before the
// relay's context sends requests' queries to it (onRelayPool). Under load
// every connection of the requests' pool is taken, and a relay that waits
// behind requests for each lookup and job insert falls behind
// (deploy/OPERATIONS.md, Sizing).
func relayDatabase(requests pgxbackend.Config) kitapp.Module {
	requests.MaxConns, requests.MinConns = relayConns, 2
	return kitpostgres.Named(relayPoolName, requests, kitpostgres.AlternateOf())
}

// newRelay builds the outbox relay on its own pool. Its claims and outcomes
// and the modules' jobs it inserts (heard) hold the pool itself; whatever
// the services do for it (whom it tells, a notification stored, joining a
// new person to the default channels) runs on it through onRelayPool.
// events is the requests' outbox, which the relay only reads through its
// own store.
func newRelay(pools relayPools, rt *realtime.Server, identityParts module.IdentityParts, chatParts module.ChatParts,
	deliveries *fanout.Service, heard *hearings, logger *slog.Logger,
) (*rhooutbox.Relay, error) {
	jobs, err := jobRegistry().InsertOnly(pools.relay.Pool(), logger)
	if err != nil {
		return nil, fmt.Errorf("relay jobs: %w", err)
	}
	heard.client = jobs
	// How long jobs wait and how many River discards (JobsWaiting,
	// JobsDiscarded); the relay's metrics say how long its oldest pending
	// entry waits (OutboxBehind).
	_, err = riverqueue.NewBacklogCollector(pools.requests.Pool(), riverqueue.WithSchema(migrations.JobsSchema), riverqueue.WithLogger(logger))
	if err != nil {
		return nil, err
	}
	return rhooutbox.NewRelay(outbox.Table(pools.relay),
		onRelayPool{next: outboxRoutes(publisher(rt, identityParts, chatParts, heard), deliveries), pools: pools}, logger,
		rhooutbox.WithPublishKey(outbox.PublishKey(identity.AdminsTopic)), rhooutbox.WithMaxConcurrentPublishes(relayPublishes),
		rhooutbox.WithMetrics(relayMetrics("outbox"))), nil
}

// relayPools are the api's two pools: the requests' and the relay's.
type relayPools struct{ requests, relay *pgxbackend.Pool }

// onRelayPool publishes each entry with a context that sends the queries
// of every store built on the requests' pool to the relay's. Only the
// relay's own context carries it, which never reaches a request, so a
// request never takes a connection of the relay's.
type onRelayPool struct {
	next  rhooutbox.Publisher
	pools relayPools
}

// Publish implements rhooutbox.Publisher.
func (p onRelayPool) Publish(ctx context.Context, e rhooutbox.Entry) error {
	return p.next.Publish(pgxbackend.WithPool(ctx, p.pools.requests, p.pools.relay), e)
}

// notifyPublisher hands the outbox entries of outbox.Notify to notify's deliver
// part; the relay retries an entry that fails.
type notifyPublisher struct{ deliveries *fanout.Service }

// Publish implements rhooutbox.Publisher.
func (p notifyPublisher) Publish(ctx context.Context, e rhooutbox.Entry) error {
	return p.deliveries.Deliver(ctx, e.MessageType, e.Payload)
}

// outboxRoutes sends realtime events to Centrifuge and notification
// requests to notify; any other topic fails, so a misrouted entry shows.
func outboxRoutes(live rhooutbox.Publisher, deliveries *fanout.Service) *rhooutbox.Multiplex {
	m := rhooutbox.NewMultiplex()
	m.Register(outbox.Realtime, live)
	m.Register(outbox.Notify, notifyPublisher{deliveries})
	return m
}

// writers are a role's outbox writers on one outbox: the cores' (chat,
// identity, notify), whose conversation changes chat positions itself
// and who is told it says in headers (changes.Headers), and the modules'
// and compliance's, whose changes of a conversation take their position
// through chatpostgres.Positioning, which also strips such headers.
type writers struct{ cores, modules *outbox.Writer }

// newWriters writes into store; wake tells the relay of a commit (nil in
// the work role, whose commits notify outboxChannel).
func newWriters(store rhooutbox.Inserter, wake func()) writers {
	return writers{cores: outbox.NewWriter(store, wake), modules: outbox.NewWriter(chatpostgres.Positioning(store), wake)}
}

// auditRelayConns are the audit relay's connections: one that claims and
// marks; it chains on the requests' pool, as the api's own entries.
const auditRelayConns = 1

// startAuditRelay runs the relay that chains the entries the work role
// hands over (auditing.Handover), one at a time, from their own outbox: a
// burst of them never fills the claims of the relay of live events and
// notifications. The work role's commits wake both (listenForWork).
func startAuditRelay(background func(string, func(context.Context) error), pools relayPools, audits *audit.Service,
	kinds auditing.Kinds, grace time.Duration, logger *slog.Logger) *rhooutbox.Relay {
	receiver := auditing.Receiver{Audits: audits, Kinds: kinds, Chained: auditing.ChainedIn(pools.requests), Grace: grace, Logger: logger}
	relay := rhooutbox.NewRelay(auditing.HandoverTable(pools.relay), receiver, logger,
		rhooutbox.WithMaxAttempts(auditing.HandoverAttempts), rhooutbox.WithMetrics(relayMetrics("audit_handover")))
	background("audit-handover", func(ctx context.Context) error {
		err := relay.Start(ctx)
		stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		return errors.Join(err, relay.Stop(stop))
	})
	return relay
}

// relayMetrics are a relay's outbox_* metrics, labeled with the outbox it
// relays (relay), so OutboxBehind covers the audit handover too.
func relayMetrics(relay string) *rhooutbox.Metrics {
	return rhooutbox.NewMetrics(rhooutbox.WithRegisterer(prometheus.WrapRegistererWith(prometheus.Labels{"relay": relay}, prometheus.DefaultRegisterer)))
}

// outboxChannel is the PostgreSQL notification channel on which commits to
// the notifying outbox (notifyingOutbox) wake the api's relay; the relay polls
// only for what it missed while not listening.
const outboxChannel = "aiyori_outbox"

// listenForWork wakes the api's relay for every commit of the notifying
// outbox (the work role's and the audit log's), on a connection of its
// own; it runs until the api stops.
func listenForWork(pool *pgxbackend.Pool, wake func()) func(context.Context) error {
	return func(ctx context.Context) error { return kitoutbox.Listen(ctx, pool.Pool(), outboxChannel, wake) }
}
