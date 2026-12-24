// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"time"

	kitpostgres "github.com/bds421/rho-kit/app/postgres/v2"
	kitratelimit "github.com/bds421/rho-kit/app/ratelimit/v2"
	kitredis "github.com/bds421/rho-kit/app/redis/v2"
	kitapp "github.com/bds421/rho-kit/app/v2"
	"github.com/bds421/rho-kit/core/v2/config"
	"github.com/bds421/rho-kit/core/v2/redact"
	"github.com/bds421/rho-kit/crypto/v2/envelope"
	"github.com/bds421/rho-kit/data/queue/riverqueue/v2/periodic"
	kitoutbox "github.com/bds421/rho-kit/infra/outbox/postgres/v2"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/bds421/rho-kit/infra/v2/storage"
	"github.com/bds421/rho-kit/runtime/v2/lifecycle"
	"github.com/bds421/rho-kit/security/v2/netutil"
	goredis "github.com/redis/go-redis/v9"
	"github.com/riverqueue/river/rivertype"

	"github.com/data-insights-ai/aiyori/internal/app/auditing"
	"github.com/data-insights-ai/aiyori/internal/app/cores"
	"github.com/data-insights-ai/aiyori/internal/app/features"
	"github.com/data-insights-ai/aiyori/internal/app/idempotency"
	"github.com/data-insights-ai/aiyori/internal/app/limits"
	"github.com/data-insights-ai/aiyori/internal/app/migrations"
	"github.com/data-insights-ai/aiyori/internal/app/settings"
	"github.com/data-insights-ai/aiyori/internal/app/switches"
	"github.com/data-insights-ai/aiyori/internal/chat"
	chatpostgres "github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/identity"
	identitypostgres "github.com/data-insights-ai/aiyori/internal/identity/postgres"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// workConfig is what the work role reads beyond rho-kit's base
// configuration: the database, Redis, the blob store for the attachment
// purge, demo mode and the key-encryption key that opens stored AI keys and tokens. The
// modules read their own settings (module.Module.Work).
type workConfig struct {
	databaseURL string
	// publicURL is the identity module's setting; the work role serves no
	// request.
	publicURL *url.URL

	redisAddr     string
	redisUsername string
	redisPassword string

	storage settings.Storage
	// audit holds no key: the work role hands its entries to the api, which
	// chains them (auditing.Handover); only demo mode sets it.
	audit auditing.Config
	demo  settings.Demo
	// aiKeysKEK opens the AI providers' keys and the remote connectors'
	// tokens with the AI keys' private key (AI_KEYS_PRIVATE_KEY); work holds
	// no other key-encryption key.
	aiKeysKEK envelope.KEK

	telemetry settings.Telemetry
	switches  switchSettings
}

func loadWorkConfig() (workConfig, error) {
	c := workConfig{
		databaseURL:   config.MustGetSecret("DATABASE_URL", ""),
		redisAddr:     config.Get("REDIS_ADDR", ""),
		redisUsername: config.Get("REDIS_USERNAME", ""),
		redisPassword: config.MustGetSecret("REDIS_PASSWORD", ""),
	}
	storage, err := settings.LoadStorage(settings.StorageKeyless)
	c.storage = storage
	errs := []error{err}
	c.demo = settings.LoadDemo(c.storage, &c.audit, &errs)
	c.aiKeysKEK = settings.LoadAIKeysOpener(&errs)
	auditing.RequireTargetKey(&errs)
	c.telemetry = settings.LoadTelemetry(&errs)
	c.switches = loadSwitchSettings(&errs)
	if c.databaseURL == "" {
		errs = append(errs, redact.Safe("DATABASE_URL is required"))
	}
	if c.publicURL, err = parsePublicURL(config.Get("PUBLIC_URL", "")); err != nil {
		errs = append(errs, err)
	}
	if _, _, err := net.SplitHostPort(c.redisAddr); err != nil {
		errs = append(errs, redact.WrapSafe("REDIS_ADDR must be host:port", err))
	}
	return c, errors.Join(errs...)
}

// work runs the background jobs, apart from the API: what the modules
// Run there (the answers of assistants, with River) and the purge of
// attachments. It serves no request; its internal port answers the
// health check. Only it calls the model providers, over egress
// (docs/adr/0013-egress.md).
func work(logger *slog.Logger, version string) (err error) {
	base, err := kitapp.LoadBaseConfig(8443)
	if err != nil {
		return err
	}
	cfg, err := loadWorkConfig()
	if err != nil {
		return err
	}
	certs, err := loadRoleCertificates(base.TLS, logger)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, certs.close()) }()
	certificates, internal, databaseCert := certs.workload, certs.internal, certs.database
	redisTLS := netutil.ReloadingClientTLS(certificates)
	redisTLS.ServerName, _, _ = net.SplitHostPort(cfg.redisAddr)
	blobs, err := cfg.storage.BlobStore(context.Background())
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, storage.Close(blobs)) }()
	// The modules call the api's internal port as the work role's own
	// certificate (docs/explanation/agent-tools.md).
	apiTLS := netutil.ReloadingClientTLS(certificates)
	apiTLS.ServerName = "api"
	newIdentity, _, err := cores.Identity(cfg.publicURL, origin(cfg.publicURL), 0)
	if err != nil {
		return err
	}
	b := cfg.telemetry.With(kitapp.New(settings.ServiceName, version, base), "work", version, base, certificates).WithoutPublicServer().
		// Prometheus scrapes the internal port (INTERNAL_HOST); it admits only
		// Prometheus and the health check (internalTLS).
		With(httpServer(internal)).
		With(kitpostgres.Module(pgxbackend.Config{
			DSN: cfg.databaseURL, ClientCertificate: databaseCert, RootCAs: certs.roots, AfterEndTimeout: auditing.AfterEndTimeout,
		})).
		With(kitredis.Module(&goredis.Options{
			Addr: cfg.redisAddr, Username: cfg.redisUsername, Password: cfg.redisPassword, TLSConfig: redisTLS,
		}))
	// The caps the work role counts too (module.Limit.Work), in the same
	// Redis as the api's, so a wake counts against what messages counted.
	for _, l := range limits.WorkLimiters(features.List(), kitratelimit.WithRedis()) {
		b = b.With(l)
	}
	return b.Worker(cfg.wire(logger, blobs, newIdentity, apiTLS)).Run()
}

// A stop of the work role (a deploy, a rollout) lets the jobs it runs
// finish for jobsSoftStop, then cancels what still runs and waits up to
// jobsHardStop for it to return (rho-kit's periodic.WithSoftStop); River
// runs a canceled job again on another replica, and an answer resumes
// there (answering/jobs). The container's grace (compose.yaml, work.yaml)
// is longer than both.
const (
	jobsSoftStop = 30 * time.Second
	jobsHardStop = 10 * time.Second
	// stopHooks is what the role's shutdown hooks may take besides the
	// jobs' stop (closing the certificate source and the like).
	stopHooks = 5 * time.Second
)

// WorkStopGrace is the least time a stop of the work role must be given
// before it is killed: the jobs' soft and hard stop and its hooks. The
// deploy tests hold compose.yaml's and work.yaml's grace to it.
const WorkStopGrace = jobsSoftStop + jobsHardStop + stopHooks

// wire builds the core the modules' work needs on the infrastructure and
// starts the jobs. Their changes reach browsers through the outbox, which
// the api's relay publishes as soon as each commit notifies it
// (outboxChannel).
func (cfg workConfig) wire(logger *slog.Logger, blobs storage.Storage,
	newIdentity cores.NewIdentity, apiTLS *tls.Config,
) func(kitapp.Infrastructure) {
	return func(infra kitapp.Infrastructure) {
		background := infra.Background
		core, chatStore := cfg.core(logger, kitpostgres.Pool(infra), kitredis.Connection(infra).Client(), blobs, newIdentity, apiTLS, background)
		// The limiters the work role counts too (limits.WorkLimiters).
		core.Limiter = limits.Keyed(infra)
		switched, err := startSwitches(infra, kitpostgres.Pool(infra), cfg.switches, logger)
		if err != nil {
			background("switches", func(context.Context) error { return err })
			return
		}
		core.Switches = switched
		jobs, err := startWork(core, chatStore)
		if err != nil {
			background("jobs", func(context.Context) error { return err })
			return
		}
		infra.BackgroundWith("job-queue", jobs, lifecycle.StopBudget(jobsSoftStop+jobsHardStop))
		background("attachment-purge", cfg.storage.Purge(logger, core.ChatParts.Files))
	}
}

// core is the core the modules' work gets, on the role's pool and Redis
// client.
func (cfg workConfig) core(logger *slog.Logger, pool *pgxbackend.Pool, redis goredis.UniversalClient, blobs storage.Storage,
	newIdentity cores.NewIdentity, apiTLS *tls.Config, background func(string, func(context.Context) error),
) (module.Core, *chatpostgres.Store) {
	events := notifyingOutbox(pool)
	// The api's relay reads what the work role writes into the outbox.
	identityStore := identitypostgres.NewStore(pool, identitypostgres.WithAccountsOnly(), identitypostgres.WithOutbox(events.cores))
	// Its audit entries go to the api through an outbox of their own, whose
	// commits wake the api's audit relay as the other outbox does.
	handover := outbox.NewWriter(auditing.HandoverTable(pool, kitoutbox.WithNotify(outboxChannel)), nil)
	audits := cfg.audit.Recorder(auditing.Handover(pool, handover, logger), logger)
	// The modules learn demo mode from identity (the scripted model, what
	// a demo refuses to send out); the work role starts no visit.
	identityOptions := []identity.Option{identity.WithAudit(audits)}
	if d := cfg.demo.Settings(nil); d != nil {
		identityOptions = append(identityOptions, identity.WithDemo(*d))
	}
	identities := newIdentity(identityStore, redis, identityOptions...)
	// Only what the modules' work and the purge use: they post no
	// person's message, search nothing and follow no workspace rule, so
	// the work login reads no group and no workspace setting.
	chatStore := chatpostgres.NewStore(pool, events.cores)
	chats, chatParts := cores.Chat(chatStore, identities, blobs, cores.ChatOptions{Core: []chat.Option{chat.WithAudit(audits), chat.WithLogger(logger)}})
	return module.Core{Pool: pool, Events: events.modules, Blobs: blobs, Logger: logger, Background: background, Redis: redis,
		// The role's one egress client: what reaches public servers only
		// (ADR 0013).
		Egress: egress.New(noListedHosts), PublicURL: cfg.publicURL, AIKeys: cfg.aiKeysKEK, WorkTLS: apiTLS,
		Identity: identities, IdentityParts: cores.IdentityParts(identities, identityStore, cores.IdentityOptions{}),
		Chat: chats, ChatParts: chatParts, Audit: audits,
	}, chatStore
}

// startWork builds the modules' work, sets the core's ports they
// implement and starts the River client that works their queues, which
// leads and runs their periodic jobs, until the shutdown: it returns the
// background function that runs the client and stops it softly.
func startWork(core module.Core, chatStore *chatpostgres.Store) (func(context.Context) error, error) {
	// Core.Skills reads the works when it is asked, after they were built:
	// the assistant module provides its skills to the connectors module,
	// which it needs and so is built after.
	var works []module.BuiltWork
	core.Skills = func() module.Skills { return workSkillsOf(works) }
	works, err := module.BuildWork(features.List(), &module.Env{}, core)
	if err != nil {
		return nil, fmt.Errorf("modules: %w", err)
	}
	// A switched-off module's queues are paused and its periodic tasks
	// wait, by the module that registered each.
	owned := switches.NewWork()
	registry := jobRegistry(switches.HoldBack(core.Switches, owned))
	ported := make([]module.Built, len(works))
	for i, w := range works {
		if w.Register != nil { // a work of ports alone registers nothing
			if err := owned.Register(registry, w.Name, w.Register, w.Cleanups...); err != nil {
				return nil, err
			}
		}
		ported[i] = module.Built{Name: w.Name, Ports: w.Ports, Texts: w.Texts}
	}
	core.ChatParts.Search.SetTexts(func() []search.Texts { return textsOf(ported, core.On) })
	apiJobKinds(registry, features.List())
	// No link previews here: an assistant's answer gets none, so chat keeps
	// that no-op; the store opens an observer's answer on the module's queue,
	// and chat checks the custom emoji assistants react with.
	if err := wireCorePorts(coreServices{chat: core.Chat, chatParts: core.ChatParts, chatStore: chatStore}, ported); err != nil {
		return nil, fmt.Errorf("core ports: %w", err)
	}
	client, err := registry.Client(core.Pool.Pool(), core.Logger)
	if err != nil {
		return nil, fmt.Errorf("job queue: %w", err)
	}
	for _, w := range works {
		if w.Use != nil {
			w.Use(client)
		}
	}
	if set, ok := core.Switches.(switches.Stored); ok {
		core.Background("switches-queues", switches.Queues(client, set, switches.QueuePauses(core.Pool), owned, core.Logger))
	}
	return periodic.Run(client, periodic.WithSoftStop(jobsSoftStop, jobsHardStop)), nil
}

// apiJobKinds makes the kinds of the jobs only the api works known to the
// leading client's registry (module.JobKinds): the modules', the events
// they hear and the kept answers' checks.
func apiJobKinds(registry *periodic.Registry, modules []module.Module) {
	for _, m := range modules {
		if m.JobKinds != nil {
			m.JobKinds(registry)
		}
	}
	periodic.AddWorker(registry, &heardWorker{})
	periodic.AddWorker(registry, &idempotency.ExpiredWorker{})
}

// jobRegistry is the job queue's registry, in its schema; every job is
// tried three times, around middleware (the work role's switches.HoldBack).
func jobRegistry(middleware ...rivertype.Middleware) *periodic.Registry {
	return periodic.New(periodic.Options{Schema: migrations.JobsSchema, MaxAttempts: 3, Middleware: middleware})
}

// noListedHosts lists no internal host: the work role's egress client
// reaches public servers only (egress.Client.Connectors ignores the
// list).
func noListedHosts(context.Context, string, int) (bool, error) { return false, nil }

// notifyingOutbox is the outbox of what the api's stores do not commit,
// the work role's writes and the audit log's events: each commit that
// writes to it notifies outboxChannel, which wakes the api's relay
// (listenForWork).
func notifyingOutbox(pool *pgxbackend.Pool) writers {
	return newWriters(outbox.Table(pool, kitoutbox.WithNotify(outboxChannel)), nil)
}

// notifyingIdentities is identity's store writing its events to the
// notifyingOutbox: the store of the operator's roles, the audit log's and
// the demo reset's, outside the api's own wiring.
func notifyingIdentities(pool *pgxbackend.Pool) *identitypostgres.Store {
	return identitypostgres.NewStore(pool, identitypostgres.WithOutbox(notifyingOutbox(pool).cores))
}
