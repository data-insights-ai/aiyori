// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"net/http"
	"time"
	"uuid"

	apphttp "github.com/bds421/rho-kit/app/http/v2"
	kitpostgres "github.com/bds421/rho-kit/app/postgres/v2"
	kitratelimit "github.com/bds421/rho-kit/app/ratelimit/v2"
	kitredis "github.com/bds421/rho-kit/app/redis/v2"
	kitapp "github.com/bds421/rho-kit/app/v2"
	kitoutbox "github.com/bds421/rho-kit/infra/outbox/postgres/v2"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	rhooutbox "github.com/bds421/rho-kit/infra/v2/outbox"
	"github.com/bds421/rho-kit/infra/v2/storage"
	kitcentrifuge "github.com/bds421/rho-kit/realtime/centrifuge/v2"
	"github.com/bds421/rho-kit/security/v2/netutil"
	gocentrifuge "github.com/centrifugal/centrifuge"
	goredis "github.com/redis/go-redis/v9"

	"github.com/data-insights-ai/aiyori/internal/app/clienterrors"
	"github.com/data-insights-ai/aiyori/internal/app/cores"
	"github.com/data-insights-ai/aiyori/internal/app/features"
	"github.com/data-insights-ai/aiyori/internal/app/idempotency"
	"github.com/data-insights-ai/aiyori/internal/app/limits"
	"github.com/data-insights-ai/aiyori/internal/app/settings"
	"github.com/data-insights-ai/aiyori/internal/app/switches"
	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
	chatpostgres "github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
	chatredis "github.com/data-insights-ai/aiyori/internal/chat/redis"
	"github.com/data-insights-ai/aiyori/internal/compliance"
	compliancepostgres "github.com/data-insights-ai/aiyori/internal/compliance/postgres"
	"github.com/data-insights-ai/aiyori/internal/egress"
	internalhosts "github.com/data-insights-ai/aiyori/internal/identity/hosts"
	identityhttp "github.com/data-insights-ai/aiyori/internal/identity/httpapi"
	identitypostgres "github.com/data-insights-ai/aiyori/internal/identity/postgres"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/outbox"
	"github.com/data-insights-ai/aiyori/internal/realtime"
)

// certificateReload is how often the workload certificate is re-read from
// disk; the certs role renews it long before it ends.
const certificateReload = time.Minute

// serve runs the HTTP API. Every connection is mutual TLS: browsers reach
// it only through the web proxy, PostgreSQL and Redis only with the api's
// own certificate (docs/adr/0004-internal-mtls.md).
func serve(logger *slog.Logger, version string) (err error) {
	base, err := kitapp.LoadBaseConfig(8443)
	if err != nil {
		return err
	}
	cfg, err := loadServeConfig()
	if err != nil {
		return err
	}
	certs, err := loadRoleCertificates(base.TLS, logger)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, certs.close()) }()
	certificates, internal, databaseCert := certs.workload, certs.internal, certs.database

	// Redis and PostgreSQL ask the source on every handshake, so a renewed
	// certificate reaches new connections without a restart.
	redisTLS := netutil.ReloadingClientTLS(certificates)
	redisTLS.ServerName = cfg.redisHost()

	blobs, err := cfg.storage.BlobStore(context.Background())
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, storage.Close(blobs)) }()

	newIdentity, scopes, err := cores.Identity(cfg.publicURL, origin(cfg.publicURL), cfg.demo.SessionLength())
	if err != nil {
		return err
	}
	rt, err := realtime.NewServer(context.Background(), logger, realtime.Settings{
		SigningKey: cfg.realtimeSigningKey, Backend: realtimeBackend(cfg, redisTLS.Clone()), PublicOrigin: origin(cfg.publicURL), Lifetime: realtime.Lifetime,
	})
	if err != nil {
		return err
	}

	// Redis comes first: every limiter counts in it, so a limit holds for
	// all api replicas together (ADR 0021).
	return withKeyedLimiters(limits.WithModuleLimiters(cfg.telemetry.With(kitapp.New(settings.ServiceName, version, base), "api", version, base, certificates).
		With(kitredis.Module(&goredis.Options{
			Addr:      cfg.redisAddr,
			Username:  cfg.redisUsername,
			Password:  cfg.redisPassword,
			TLSConfig: redisTLS,
		})), features.List(), kitratelimit.WithRedis()).
		// Uploads, downloads and the realtime WebSocket get their own deadlines
		// (limits/timeouts.go), so they are not cut off after 30 seconds; every
		// other request runs on API_MAX_IN_FLIGHT slots, after the rate limit and
		// once its body arrived (limits.InFlight). The internal
		// port may leave loopback for Prometheus (INTERNAL_HOST); it admits
		// only Prometheus and the health check (internalTLS).
		With(httpServer(internal,
			apphttp.WithStackOptions(limits.StackOptions(cfg.storage.Transfers, realtime.Path)...), apphttp.WithServerOption(limits.ServerTimeouts),
			limits.InFlight(cfg.inFlight, cfg.trusted))).
		With(settings.SLOModule()).
		// The IP module counts anonymous requests before anything else runs; one
		// with a credential is counted after its lookup (limits.Credentialed).
		With(kitratelimit.IP(limits.AddressRate, time.Minute,
			kitratelimit.WithTrustedProxies(cfg.trustedProxies), kitratelimit.WithRedis(),
			kitratelimit.WithExempt(limits.Credentialed), kitratelimit.WithErrorWriter(limits.WriteRefusal)))).
		With(kitratelimit.Keyed(settings.DemoVisitLimiter, cfg.demo.VisitsPerAddress, time.Hour, kitratelimit.WithRedis())).
		With(kitpostgres.Module(cfg.database(databaseCert, certs.roots))).
		With(relayDatabase(cfg.database(databaseCert, certs.roots))).
		// The realtime connections end spread over a few seconds while
		// everything still runs (realtime.AwaitDrain).
		OnShutdown(rt.AwaitDrain).
		Router(cfg.router(logger, version, rt, blobs, newIdentity, scopes)).
		Run()
}

// withKeyedLimiters adds the limiters the api keys by something other than
// the address of an anonymous request: people and API keys (limits.Limiters),
// sign-on logout and ACS, the sign-in starts, members' invitations,
// realtime subscribes and the clients' error reports. Each counts in
// Redis, for all replicas together.
func withKeyedLimiters(b *kitapp.Builder) *kitapp.Builder {
	for _, l := range limits.Limiters(kitratelimit.WithRedis()) {
		b = b.With(l)
	}
	return b.
		With(kitratelimit.Keyed(cores.LogoutAddressLimiter, cores.LogoutAddressRate, cores.LogoutWindow, kitratelimit.WithRedis())).
		With(kitratelimit.Keyed(cores.LogoutLimiter, cores.LogoutRate, cores.LogoutWindow, kitratelimit.WithRedis())).
		With(kitratelimit.Keyed(cores.ACSAddressLimiter, cores.ACSAddressRate, cores.LogoutWindow, kitratelimit.WithRedis())).
		With(kitratelimit.Keyed(cores.LogoutKeyWarningLimiter, cores.LogoutKeyWarningRate, cores.LogoutWindow, kitratelimit.WithRedis())).
		With(kitratelimit.Keyed(cores.StartPrefixLimiter, cores.StartPrefixRate, time.Minute, kitratelimit.WithRedis())).
		With(kitratelimit.Keyed(cores.StartBackstopLimiter, cores.StartBackstopRate, time.Minute, kitratelimit.WithRedis())).
		With(kitratelimit.Keyed(cores.OAuthRegistrationPrefixLimiter, cores.OAuthRegistrationPrefixRate, time.Minute, kitratelimit.WithRedis())).
		With(kitratelimit.Keyed(cores.OAuthRegistrationLimiter, cores.OAuthRegistrationRate, time.Minute, kitratelimit.WithRedis())).
		With(kitratelimit.Keyed(cores.OwnerRequestLimiter, cores.OwnerRequestRate, cores.OwnerRequestWindow, kitratelimit.WithRedis())).
		With(kitratelimit.Keyed(cores.MemberInviteLimiter, cores.MemberInviteRate, cores.MemberInviteWindow, kitratelimit.WithRedis())).
		With(kitratelimit.Keyed(realtime.SubscribeLimiter, realtime.SubscribeRate, time.Minute, kitratelimit.WithRedis())).
		With(kitratelimit.Keyed(clienterrors.PerCallerLimiter, clienterrors.PerCallerRate, clienterrors.Window, kitratelimit.WithRedis())).
		With(kitratelimit.Keyed(clienterrors.AllLimiter, clienterrors.AllRate, clienterrors.Window, kitratelimit.WithRedis()))
}

// router wires the core and the modules on the infrastructure the kit
// started and returns the api's handler. The relay hands new messages to
// the outgoing webhooks and the modules too, on its own pool (newRelay).
func (cfg serveConfig) router(logger *slog.Logger, version string, rt *realtime.Server, blobs storage.Storage,
	newIdentity cores.NewIdentity, scopes *identityhttp.Scopes,
) kitapp.RouterFunc {
	return func(infra kitapp.Infrastructure) http.Handler {
		pool, relayPool := kitpostgres.Pool(infra), kitpostgres.NamedPool(infra, relayPoolName)
		// Every store writes into one outbox; each commit wakes its relay, and
		// what the work role commits wakes it through PostgreSQL (outboxChannel).
		var relay *rhooutbox.Relay
		events := newWriters(outbox.Table(pool), func() { relay.Wake() })
		insert, set, err := cfg.jobsAndSwitches(infra, pool, logger)
		if err != nil {
			return stopWith(infra, "jobs", err)
		}
		m, heard := modules{}, &hearings{}
		identities := identitypostgres.NewStore(pool, identitypostgres.WithOutbox(events.cores))
		// Every outside HTTP call but the model providers' (ADR 0013); sign-on,
		// admins' integrations and dictation reach the internal hosts identity
		// lists, whichever modules are on.
		client := egress.New(internalhosts.Allowed(identities))
		audits, err := cfg.audits(infra, pool, logger)
		if err != nil { // auditing.LoadConfig checks what it checks; should it fail, the api stops
			return stopWith(infra, "audit-log", err)
		}
		redis, visits := kitredis.Connection(infra).Client(), kitratelimit.KeyedLimiter(infra, settings.DemoVisitLimiter)
		rt.Subscribes = kitratelimit.KeyedLimiter(infra, realtime.SubscribeLimiter)
		signOn, err := cores.SignOn(cfg.kek, redis, client, signOnLimits(infra), logger)
		if err != nil { // the key was checked with the configuration
			return stopWith(infra, "sign-on", err)
		}
		if rt.Identities, err = cfg.demo.Identities(newIdentity, identities, redis, visits, identityOptions(infra, rt, audits, blobs)...); err != nil {
			return stopWith(infra, "demo-mode", err)
		}
		identityParts := cores.IdentityParts(rt.Identities, identities, identityPartOptions(infra, signOn, client, logger))
		c := cfg.chatAndNotify(pool, events.cores, redis, rt, identityParts, audits, blobs, logger)
		if relay, err = newRelay(relayPools{requests: pool, relay: relayPool}, rt, identityParts, c.chatParts, c.notifyParts.Fanout, heard, logger); err != nil {
			return stopWith(infra, "outbox-relay", err)
		}
		m = modules{
			identities: rt.Identities, identityParts: identityParts, notifications: c.notifications, notifyParts: c.notifyParts, chats: rt.Chats, chatParts: c.chatParts,
			kept: keptAnswers(infra, pool, heard, c.chatStore, logger), audits: audits, limits: limits.APIOf(infra, redis), reports: reportLimits(infra),
			switches: set, switching: switches.NewService(set, audits, events.modules),
		}
		infrastructure := module.Core{
			Pool: pool, Events: events.modules, Blobs: blobs, Logger: logger, Background: infra.Background,
			Redis: redis, Insert: insert, Egress: client, PreviewClient: client.Previews(), Limiter: limits.Keyed(infra), Switches: set,
		}
		ports := coreServices{
			chat: rt.Chats, chatParts: c.chatParts, chatStore: c.chatStore,
			notify: c.notifications, signOn: identityParts.SignOn, identity: rt.Identities, audits: audits,
		}
		// The modules are built before the relay and the routes reach chat.
		m.features, err = buildFeatures(cfg.withCores(infrastructure, &m), heard, ports)
		if err != nil {
			return stopWith(infra, "modules", err)
		}
		rt.Run(infra.Background, relay)
		handed := startAuditRelay(infra.Background, relayPools{requests: pool, relay: relayPool}, audits, rt.Identities.Kinds, cfg.audit.HandoverGrace, logger)
		infra.Background("outbox-listen", listenForWork(relayPool, func() { relay.Wake(); handed.Wake() }))
		m.compliance = cfg.compliance(pool, events.modules, m, logger)
		cfg.startRounds(infra.Background, logger, m, m.compliance)
		handler, internal, err := routes(logger, version, origin(cfg.publicURL), m, scopes, rt.Routes(), cfg.trusted)
		if err != nil {
			return stopWith(infra, "routes", err)
		}
		return withInternal(cfg.allowedPeers, handler, internal)
	}
}

// audits starts the audit log and its key rotation. The log commits its
// entries itself; their events wake the relay through PostgreSQL, as the
// work role's do.
func (cfg serveConfig) audits(infra kitapp.Infrastructure, pool *pgxbackend.Pool, logger *slog.Logger) (*audit.Service, error) {
	auditLog := cfg.audit.Log(pool, logger, notifyingIdentities(pool))
	audits, err := cfg.audit.Service(auditLog, logger)
	if err != nil {
		return nil, err
	}
	infra.Background("audit-chain-key", auditLog.RecordRotation)
	return audits, nil
}

// publisher is the outbox relay's realtime publisher with the cores'
// reactions: joining the default channels, ending what a disabled account
// observed, telling the direct conversations of a disabled or enabled
// one, admitting a guest to its channels, telling the admins that the
// statistics changed and reconnecting an account whose
// rights changed.
func publisher(rt *realtime.Server, identityParts module.IdentityParts, chatParts module.ChatParts, heard *hearings) realtime.Publisher {
	return realtime.Publisher{
		Node:   realtime.KitNode{Node: rt.Node},
		Joined: chatParts.Channels.JoinDefaults, Disabled: cores.Disabled(chatParts.Observing, chatParts.Channels),
		Enabled:  chatParts.Channels.TellDirectPartners,
		Admitted: cores.AdmitGuest(identityParts.Guests, chatParts.Channels), Reconnect: rt.Reconnect, Guests: rt.Identities.Guests, Hand: heard.hand,
		Members: chatParts.Changes.Members, Followers: chatParts.Changes.Followers, Admins: rt.Identities.AdminIDs,
		Coalesced: rt.PublishHead, Lifetime: rt.Tokens.Lifetime(),
		FollowHead: rt.FollowHead, PrivateHead: rt.PrivateHead, PresenceChanged: chatParts.Presence.Changed,
	}
}

// compliance is the retention and personal data of the modules m holds,
// whose changes go through events.
func (cfg serveConfig) compliance(pool *pgxbackend.Pool, events *outbox.Writer, m modules, logger *slog.Logger) *compliance.Service {
	parts := personalParts(m.features)
	if m.kept != nil {
		parts = append(parts, m.kept.Personal())
	}
	return compliance.NewService(compliance.Deps{
		Store:         compliancepostgres.NewStore(pool, events),
		Accounts:      module.NewAccounts(m.identities, m.identityParts),
		Chats:         cores.ChatRecords(m.chats, m.chatParts),
		Notifications: module.NewNotifications(m.notifications, m.notifyParts),
		Audit:         m.audits, Parts: parts, Hold: legalHold(m.features),
	}, compliance.Fixed{RunRetention: cfg.retention.RunRetention, AuditRetention: cfg.audit.Retention}, compliance.WithLogger(logger))
}

// signOnLimits are the limiters serve registered for single sign-on's
// anonymous calls.
func signOnLimits(infra kitapp.Infrastructure) cores.SignOnLimits {
	return cores.SignOnLimits{
		LogoutsPerAddress:  kitratelimit.KeyedLimiter(infra, cores.LogoutAddressLimiter),
		LogoutsPerProvider: kitratelimit.KeyedLimiter(infra, cores.LogoutLimiter),
		ACSPerAddress:      kitratelimit.KeyedLimiter(infra, cores.ACSAddressLimiter),
		LogoutKeyWarnings:  kitratelimit.KeyedLimiter(infra, cores.LogoutKeyWarningLimiter),
	}
}

// reportLimits are the limiters serve registered for the clients' error
// reports.
func reportLimits(infra kitapp.Infrastructure) clienterrors.Limits {
	return clienterrors.Limits{
		PerCaller: kitratelimit.KeyedLimiter(infra, clienterrors.PerCallerLimiter),
		All:       kitratelimit.KeyedLimiter(infra, clienterrors.AllLimiter),
	}
}

// startRounds starts serve's periodic work: retention, the guests whose
// access ended, the sessions, keys and invitations over, notify's announcements of availability, the SAML
// providers' metadata, the malware scans and the polls' closing and
// reminders.
func (cfg serveConfig) startRounds(background func(string, func(context.Context) error), logger *slog.Logger,
	m modules, policies *compliance.Service,
) {
	background("retention-sweep", cfg.retention.Sweep(logger, policies))
	background("guest-sweep", cfg.retention.SweepGuests(logger, m.identityParts.Guests))
	background("oauth-sweep", cfg.retention.SweepOAuth(logger, m.identityParts.OAuth))
	background("ended-access-sweep", cfg.retention.SweepAccess(logger, m.identityParts.Records))
	background("availability-announce", cfg.notify.Announce(logger, m.notifyParts.Availability))
	background("saml-metadata", cfg.signOn.RefreshMetadata(logger, m.identityParts.SignOn))
	// The api alone holds the blob store's key, so it sends uploads to the
	// malware scanner (ADR 0013).
	background("attachment-scans", m.chatParts.Files.RunScans(logger, files.ScanInterval))
	// Polls close at their time and remind once (docs/explanation/documents-and-polls.md).
	background("poll-round", m.chatParts.Polls.Run(logger, polls.RoundInterval))
}

// stopWith stops the api at start with err, as the task name: the router
// cannot return an error, a failing background task stops the service.
func stopWith(infra kitapp.Infrastructure, name string, err error) http.Handler {
	infra.Background(name, func(context.Context) error { return err })
	return http.NotFoundHandler()
}

// realtimeBackend is Centrifuge's broker and presence on the api's Redis.
func realtimeBackend(cfg serveConfig, tlsConfig *tls.Config) kitcentrifuge.BackendFactory {
	return kitcentrifuge.RedisBackend(kitcentrifuge.RedisBackendConfig{
		Shards: []gocentrifuge.RedisShardConfig{{
			Address: cfg.redisAddr, User: cfg.redisUsername, Password: cfg.redisPassword, TLSConfig: tlsConfig,
		}},
		Prefix: settings.ServiceName,
	})
}

// chatOptions are chat's limits and where its presence lives: in Redis,
// typing told on the node and states through the realtime server, with who
// appears offline from realtime.Appearance and do not disturb from
// realtime.Availability.
func chatOptions(redis goredis.Cmdable, rt *realtime.Server, appearance presence.Appearance, dnd presence.DoNotDisturb) cores.ChatOptions {
	return cores.ChatOptions{
		Files: []files.Option{files.WithMaxDownloads(settings.MaxOpenDownloads), files.WithMaxUploads(settings.MaxOpenUploads)},
		Presence: []presence.Option{
			presence.WithLive(chatredis.NewPresence(redis, chatredis.Prefix), realtime.LivePublisher{Node: realtime.KitNode{Node: rt.Node}}),
			presence.WithAppearance(appearance),
			presence.WithStates(rt, rt), presence.WithDoNotDisturb(dnd),
		},
	}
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

// messageStates reads whether messages were edited or deleted, reading no
// text; one that retention removed or that was never committed is left
// out.
type messageStates interface {
	MessageStates(ctx context.Context, ids []uuid.UUID) ([]chatpostgres.MessageState, error)
}

// keptAnswers is the store of the answers to requests with an
// Idempotency-Key, with its sweep started. An edited, deleted or expired
// message's answers give way to its 410: on its outbox event (heard.kept),
// or when it changed before its answer was kept.
func keptAnswers(infra kitapp.Infrastructure, pool *pgxbackend.Pool, heard *hearings, messages messageStates, logger *slog.Logger) *idempotency.Kept {
	kept := idempotency.NewStore(pool.Pool(), func(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]idempotency.Change, error) {
		found, err := messages.MessageStates(ctx, ids)
		if err != nil {
			return nil, err
		}
		return messageChanges(ids, found), nil
	})
	heard.kept = kept
	infra.Background("idempotency-sweep", idempotency.Sweep(kept, logger))
	return kept
}

// messageChanges is what became of each of ids, of which found are the
// messages still stored: one not found was removed by retention or never
// committed.
func messageChanges(ids []uuid.UUID, found []chatpostgres.MessageState) map[uuid.UUID]idempotency.Change {
	out := make(map[uuid.UUID]idempotency.Change, len(ids))
	for _, id := range ids {
		out[id] = idempotency.Deleted
	}
	for _, m := range found {
		switch {
		case m.Deleted:
			out[m.ID] = idempotency.Deleted
		case m.Edited:
			out[m.ID] = idempotency.Edited
		default:
			out[m.ID] = idempotency.Unchanged
		}
	}
	return out
}
