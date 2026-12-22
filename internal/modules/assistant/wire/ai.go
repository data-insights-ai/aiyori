// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"log/slog"
	"strconv"
	"time"
	"uuid"

	answerjobs "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/answering/jobs"

	"github.com/bds421/rho-kit/core/v2/config"
	"github.com/bds421/rho-kit/core/v2/redact"
	"github.com/bds421/rho-kit/crypto/v2/envelope"
	"github.com/bds421/rho-kit/data/lock/redislock/v2"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	goredis "github.com/redis/go-redis/v9"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/clients/llm"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/embeddings"
	assistantpostgres "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	assistantredis "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/redis"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs/admission"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills/proposals"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// defaultAnswerTTL keeps a command's answer long enough for a browser
// that reconnects to fetch it, and no longer (docs/explanation/security.md).
const defaultAnswerTTL = 10 * time.Minute

// busyWait is how long an answer waits whose person has too many runs
// going before it tries again.
const busyWait = 2 * time.Second

// stopWorkers is how many stopped answers the work role ends at once; each
// is a few writes.
const stopWorkers = 2

// aiConfig is the model catalog and client, the configured fallback key
// and the limits of runs (docs/reference/configuration.md).
type aiConfig struct {
	provider *llm.Provider
	// fallback pays as the organization's key of AI_PROVIDER while the
	// store holds none (docs/explanation/assistants.md#who-pays); nil without AI_ORGANIZATION_KEY.
	fallback *billing.Fallback
	limits   runs.Limits
	// maxRuns is how many answers run at once in all: the River queue's
	// worker count.
	maxRuns int
	// slots bound the model calls at once, maxRuns in this process and the
	// limit per person across the work replicas, for answers and commands
	// together; the work role builds them on its Redis (runSlots).
	slots *admission.Slots
	// stops end the work role's runs of an answer someone stopped: its
	// model call and its sandbox runs.
	stops *admission.Stops
	// runs records the work role's runs; every finished run tells the
	// admins and who asked of its usage (workRuns).
	runs *assistantpostgres.Store
	// answerTTL is how long a slash command's answer is kept after its
	// last write, unless its caller dismisses it before.
	answerTTL time.Duration
	// searchWait is how long a workspace search waits for its question's
	// vector; embedBatch how many queued messages a pass embeds at most.
	searchWait time.Duration
	embedBatch int
	// providerName (AI_PROVIDER), fakeDelay (AI_FAKE_DELAY), the fallback
	// key's secret (AI_ORGANIZATION_KEY, the work role's alone) and its
	// limit in demo mode (DEMO_AI_LIMIT) make the provider and the fallback
	// once the demo mode is known (open).
	providerName string
	fakeDelay    time.Duration
	secret       runs.Secret
	demoLimit    billing.Micros
}

// loadAIConfig reads the provider and the limits, and with key the
// configured fallback key: only the work role, which pays with it, holds it.
func loadAIConfig(env *module.Env, key bool) aiConfig {
	d := runs.DefaultLimits
	c := aiConfig{
		maxRuns: env.PositiveInt("AI_MAX_RUNS", 4),
		limits: runs.Limits{
			MaxOutputTokens:         env.PositiveInt("AI_MAX_OUTPUT_TOKENS", d.MaxOutputTokens),
			ContextTokens:           env.PositiveInt("AI_CONTEXT_TOKENS", d.ContextTokens),
			ContextMessages:         env.PositiveInt("AI_CONTEXT_MESSAGES", d.ContextMessages),
			RunTimeout:              env.Duration("AI_RUN_TIMEOUT", d.RunTimeout),
			PerPerson:               env.PositiveInt("AI_MAX_RUNS_PER_PERSON", d.PerPerson),
			PerPersonPerHour:        env.PositiveInt("AI_RUNS_PER_PERSON_PER_HOUR", d.PerPersonPerHour),
			EvaluationsPerHour:      env.PositiveInt("AI_EVALUATIONS_PER_PERSON_PER_HOUR", d.EvaluationsPerHour),
			SearchesPerHour:         env.PositiveInt("AI_SEARCHES_PER_PERSON_PER_HOUR", d.SearchesPerHour),
			ObserveDecisionsPerHour: env.PositiveInt("AI_OBSERVE_DECISIONS_PER_CHANNEL_PER_HOUR", d.ObserveDecisionsPerHour),
			ObserveAnswersPerHour:   env.PositiveInt("AI_OBSERVE_ANSWERS_PER_CHANNEL_PER_HOUR", d.ObserveAnswersPerHour),
			EventRuleRunsPerHour:    env.PositiveInt("AI_EVENT_RULE_RUNS_PER_CHANNEL_PER_HOUR", d.EventRuleRunsPerHour),
			FlushEvery:              env.Duration("AI_STREAM_FLUSH", d.FlushEvery),
			MaxToolCalls:            env.PositiveInt("AI_MAX_TOOL_CALLS", d.MaxToolCalls),
			ConfirmFor:              env.Duration("AI_CONFIRMATION_TTL", d.ConfirmFor),
		},
	}
	c.answerTTL = env.Duration("AI_COMMAND_ANSWER_TTL", defaultAnswerTTL)
	c.searchWait = env.Duration("AI_SEARCH_WAIT", embeddings.DefaultSearchWait)
	c.embedBatch = env.PositiveInt("AI_EMBED_BATCH", embeddings.DefaultEmbedBatch)
	c.stops = admission.NewStops()
	c.limits.StaleAnswerAfter = env.Duration("AI_STALE_ANSWER_AFTER", answerjobs.StaleAfter(c.limits.AnswerTime()))
	if config.Get("AI_FAKE_DELAY", "") != "" {
		c.fakeDelay = env.Duration("AI_FAKE_DELAY", 0)
	}
	c.providerName = config.Get("AI_PROVIDER", "anthropic")
	if key {
		c.secret = runs.Secret(config.MustGetSecret("AI_ORGANIZATION_KEY", ""))
	}
	c.demoLimit = loadDemoAILimit(env)
	return c
}

// open makes the provider and the fallback key in demo mode or out of it:
// the scripted provider runs only in demo mode, where the fallback key has
// a monthly limit.
func (c *aiConfig) open(demo demoMode) error {
	var opts []llm.Option
	if c.fakeDelay > 0 {
		opts = append(opts, llm.WithFakeDelay(c.fakeDelay))
	}
	if demo.on {
		opts = append(opts, llm.WithScriptedLanguage(demo.language))
	}
	name := c.providerName
	provider, err := llm.New(name, opts...)
	if err != nil {
		return err
	}
	c.provider = provider
	switch {
	case name == llm.Scripted && !demo.on:
		return redact.Safe("AI_PROVIDER=scripted needs DEMO_MODE=true")
	case name == llm.Fake, name == llm.Scripted:
		// These models ignore their key, so every role has it without one.
		c.fallback = &billing.Fallback{Provider: name}
	case c.secret != "":
		c.fallback = &billing.Fallback{Provider: name, Secret: c.secret}
		if demo.on {
			c.fallback.MonthlyLimit = &c.demoLimit
		}
	}
	return nil
}

// defaultDemoAILimit is what the configured AI key may spend between two
// resets of the demo, in US dollars.
const defaultDemoAILimit = 1.0

// loadDemoAILimit reads DEMO_AI_LIMIT, which bounds the configured AI key's
// spend in demo mode: a monthly limit the reset starts again.
func loadDemoAILimit(env *module.Env) billing.Micros {
	usd := defaultDemoAILimit
	if raw := config.Get("DEMO_AI_LIMIT", ""); raw != "" {
		var err error
		if usd, err = strconv.ParseFloat(raw, 64); err != nil || usd <= 0 {
			env.Fail(redact.Safe("DEMO_AI_LIMIT must be a positive amount of US dollars"))
		}
	}
	limit, err := billing.FromUSD(usd)
	if err != nil {
		env.Fail(redact.WrapSafe("DEMO_AI_LIMIT", err))
	}
	return limit
}

// changesTold tells other screens of the changes of AI keys and skills:
// to the admins, through the outbox. The zero value, the work role's,
// which changes neither, tells none.
type changesTold struct {
	admins *identity.Service
	outbox []assistantpostgres.Option
	// demoOn is the installation's demo mode, which identity holds (demoOf).
	demoOn bool
}

// tellChanges tells admins of the changes through the api's outbox,
// waking its relay.
func tellChanges(admins *identity.Service, events *outbox.Writer, demo bool) changesTold {
	return changesTold{admins: admins, demoOn: demo, outbox: []assistantpostgres.Option{assistantpostgres.WithOutbox(events)}}
}

// skills is the api's skills service, which manages them.
func (c changesTold) skills(store skills.Store, chats *chat.Service, assistants *assistant.Service, audits skills.Audit, logger *slog.Logger) *skills.Service {
	return skills.NewService(skills.Ports{
		Store: store, Channels: chats, Assistants: assistants, Admins: c.admins, Audit: audits, Demo: c.demo(), Logger: logger,
	})
}

// billingAdmins is the admins port, nil without admins: a nil
// *identity.Service would not be a nil interface.
func (c changesTold) billingAdmins() billing.Admins {
	if c.admins == nil {
		return nil
	}
	return c.admins
}

// newBilling is the billing of assistants on store and spend, its
// keys sealed under the secrets' key-encryption key.
func newBilling(
	store billing.Store, spend billing.Spend, redis goredis.Cmdable, kek envelope.KEK, cfg aiConfig,
	chats chatParts, audits billing.Audit, logger *slog.Logger, told changesTold,
) *billing.Service {
	return billing.NewService(billing.Ports{
		Store: store, Spend: spend,
		Sealer: envelope.NewBox(kek, keySealPurpose), Channels: chats, Pauses: chats,
		Embeddings: chats, Admins: told.billingAdmins(), Models: cfg.provider, Audit: audits,
		Fallback: cfg.fallback, Announced: announced(redis, cfg), Logger: logger, Demo: told.demo(),
		RunsPerHour: cfg.limits.PerPersonPerHour,
	})
}

// keySealPurpose binds sealed provider keys to their use.
const keySealPurpose = "assistant/provider-key/v1"

// runSkills are the approved skills runs read: the work role reads them
// and changes none.
func runSkills(pool *pgxbackend.Pool) *skills.Service {
	return skills.NewService(skills.Ports{Store: assistantpostgres.NewSkills(pool)})
}

// announced is the work role's announcement of its fallback key, for a
// role that holds no key (serve); nil where the key is.
func announced(redis goredis.Cmdable, cfg aiConfig) billing.Announced {
	if cfg.fallback != nil {
		return nil
	}
	return assistantredis.NewFallback(redis, assistantredis.FallbackKey)
}

// demo reports demo mode in the api; the work role changes nothing it
// would refuse.
func (c changesTold) demo() bool { return c.demoOn }

// demoMode is the installation's demo mode, which identity holds
// (identity.WithDemo): the scripted model, the limit on the configured
// key and what the module refuses to send out.
type demoMode struct {
	on       bool
	language string
}

// demoOf is the demo mode of the core's identity.
func demoOf(core module.Core) demoMode {
	if core.Identity == nil || !core.Identity.Demo() {
		return demoMode{}
	}
	return demoMode{on: true, language: core.Identity.DemoLanguage()}
}

// runSlots are the model calls' slots: AI_MAX_RUNS in this process and
// AI_MAX_RUNS_PER_PERSON per person or observed channel across every work
// replica, as leases in the work role's Redis.
func runSlots(redis goredis.UniversalClient, c aiConfig, logger *slog.Logger) *admission.Slots {
	var shared admission.SharedSlots
	if redis != nil {
		shared = redislock.NewSlots(redis, max(c.limits.PerPerson, 1),
			redislock.WithSlotsPrefix(assistantredis.RunsPrefix), redislock.WithSlotsLogger(logger))
	}
	return admission.NewSlots(c.maxRuns, c.limits.PerPerson, shared)
}

// runProposals keeps what the work role's runs propose of skills: stored
// with the notifications of whoever may write the skill, in the outbox,
// which the api's relay delivers.
func runProposals(pool *pgxbackend.Pool, events *outbox.Writer, identities module.Accounts, chats *chat.Service) *proposals.Service {
	store := assistantpostgres.NewSkills(pool)
	// The skills service only names who may write a scope (Writers): the
	// work role writes no skill.
	writers := skills.NewService(skills.Ports{Store: store, Channels: chats, Assistants: assistantOwners{identities}, Admins: identities.Core()})
	return proposals.NewService(proposals.Ports{
		Store:  assistantpostgres.NewSkillProposals(pool, assistantpostgres.WithOutbox(events)),
		Skills: store, Writer: writers,
	})
}

// apiProposals lists and decides the proposals in the api, writing the
// skills through skills, as the person who decides.
func (c changesTold) apiProposals(store proposals.Store, skills *skills.Service, audits proposals.Audit) *proposals.Service {
	return proposals.NewService(proposals.Ports{Store: store, Writer: skills, Audit: audits})
}

// assistantOwners names an assistant's owner from its account, which the
// work role reads without a caller; it manages none.
type assistantOwners struct{ accounts module.Accounts }

// Managed implements skills.Assistants: the work role manages no
// assistant's skills.
func (assistantOwners) Managed(context.Context, uuid.UUID) (assistant.Assistant, error) {
	return assistant.Assistant{}, assistant.ErrForbidden
}

// OwnerOf implements skills.Assistants.
func (a assistantOwners) OwnerOf(ctx context.Context, id uuid.UUID) (*uuid.UUID, error) {
	account, err := a.accounts.AssistantAccount(ctx, id)
	if err != nil {
		return nil, err
	}
	return account.OwnerID, nil
}
