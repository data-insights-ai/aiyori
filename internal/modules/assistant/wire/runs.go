// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"errors"
	"log/slog"
	"time"
	"uuid"

	answerjobs "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/answering/jobs"
	commandjobs "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/commands/jobs"
	feedbackjobs "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/feedback/jobs"
	jobqueue "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/queue"
	taskjobs "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tasks/jobs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools/searching"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/embeddings"
	"github.com/data-insights-ai/aiyori/internal/outbox"

	assistantredis "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/redis"

	"github.com/bds421/rho-kit/data/queue/riverqueue/v2/periodic"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	goredis "github.com/redis/go-redis/v9"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/answering"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/commands"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/feedback"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/httpapi/moduletools"
	assistantpostgres "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tasks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
)

// answerWork is what the work role's River client sweeps every minute:
// the answers, the slash commands and the long jobs left open.
type answerWork struct {
	sweep    *answerjobs.Sweeper
	commands *commandjobs.CommandSweeper
	// longJobs ends the long jobs whose River job is gone; nil without them.
	longJobs *taskjobs.LongJobSweeper
}

// registerAnswering has the work role's River client work answers with
// answerer, commands with theirs and connectors' long jobs with
// longJobs, at most AI_MAX_RUNS at once,
// and sweep every minute. queue enqueues on that client: the work role's
// chat store opens an observer's answer with it.
func registerAnswering(registry *periodic.Registry, pool *pgxbackend.Pool, cfg aiConfig, queue *jobQueue,
	answerer *answering.Answerer, commands *commands.CommandWorker, longJobs *tasks.LongJobs, chats answerjobs.Stale,
) *answerWork {
	registry.Queue(jobqueue.Name, cfg.maxRuns)
	periodic.AddWorker(registry, answerjobs.NewWorker(answerer, busyWait))
	periodic.AddWorker(registry, answerjobs.NewObserveWorker(answerer, busyWait))
	periodic.AddWorker(registry, commandjobs.NewCommandWorker(commands, busyWait))
	periodic.AddWorker(registry, taskjobs.NewLongJobWorker(longJobs))
	// Stops get workers of their own: they end runs that hold the others.
	registry.Queue(answerjobs.StopQueueName, stopWorkers)
	periodic.AddWorker(registry, answerjobs.NewStopWorker(answerer))
	a := &answerWork{
		sweep: &answerjobs.Sweeper{Stale: chats, Live: queue, Answers: answerer, After: cfg.limits.StaleAnswerAfter, Now: time.Now},
		// A command's job waits busy or runs within RunTimeout; past it with
		// no job its run is stuck.
		commands: &commandjobs.CommandSweeper{Runs: cfg.runs, Live: queue.LiveCommands, Commands: commands,
			After: cfg.limits.RunTimeout, Now: time.Now},
	}
	if longJobs != nil {
		// A kept job is queued right after; a minute past it, it has none.
		a.longJobs = &taskjobs.LongJobSweeper{Jobs: longJobs, Live: queue, After: jobqueue.SweepEvery, Now: time.Now}
	}
	registry.Every(answerjobs.SweepName, jobqueue.SweepEvery, func(ctx context.Context) error {
		_, err := a.sweep.Sweep(ctx)
		_, commandsErr := a.commands.Sweep(ctx)
		_, waitingErr := answerer.ExpireWaiting(ctx)
		var longJobsErr error
		if a.longJobs != nil {
			_, longJobsErr = a.longJobs.Sweep(ctx)
		}
		return errors.Join(err, commandsErr, waitingErr, longJobsErr)
	})
	return a
}

// newAnswerer builds the answerer on the chat and identity services, with
// the run's hooks on every tool call; it audits each answer and tool call.
func newAnswerer(pool *pgxbackend.Pool, events *outbox.Writer, cfg aiConfig, chats chatParts, identities module.Accounts, bills runs.Billing,
	audits assistant.Audit, conns runs.Connectors, scripts sandbox.SandboxRuns, sandbox sandboxConfig, later laterPorts, logger *slog.Logger,
) *answering.Answerer {
	store := cfg.runs
	bound := assistantpostgres.NewHooks(pool, events, nil)
	// The api writes the trust rules' counts; the work role reads them.
	api, _ := later.modules.(*moduletools.Client)
	return answering.NewAnswerer(answering.AnswererPorts{
		Turn: answering.TurnPorts{
			Store: store, Runs: store, Accounts: identities, Models: cfg.provider, Writer: cfg.provider, Chat: chats, People: identities,
			Summaries: assistantpostgres.NewSummaries(pool, nil), Callers: identities, Audit: audits,
		},
		Tools: answering.ToolPorts{
			Hooks:     hooks.NewService(hooks.Ports{Store: bound}),
			TrustUses: func(run uuid.UUID) runs.TrustUses { return moduletools.Uses{Run: run, Reads: bound, Counts: api} },
			Skills:    runSkills(pool), SkillProposals: runProposals(pool, events, identities, chats.chatCore),
			Connectors: conns, ModuleTools: later.modules, Reminders: later.reminders, Later: later.tasks, LongJobs: later.queue, Memory: later.memories,
			Polls: chats, Browser: sandbox.browser, Workspace: later.files, Command: sandbox.command, Fetcher: later.fetcher, Searcher: later.searcher,
			Search: chats, Questions: questions(later.workspace), Handbook: later.handbook,
			On: later.on,
		},
		Spend: answering.SpendPorts{Billing: bills, Slots: cfg.slots, Spent: later.spent},
		Waits: answering.WaitPorts{Confirmations: bound, Progress: store, SandboxRuns: scripts, Sandbox: sandbox.limits, Stops: cfg.stops,
			Held: assistantpostgres.NewStore(pool)},
		Log: logger,
	}, cfg.limits)
}

// newCommandWorker answers the slash commands serve started: it reads as
// the caller, pays with the key's secret, streams into the answers in
// Redis and tells the caller through the outbox; it shares the answers'
// slots and audits each answer.
func newCommandWorker(pool *pgxbackend.Pool, redis goredis.Cmdable, events *outbox.Writer, cfg aiConfig, chats chatParts,
	identities module.Accounts, bills runs.Billing, audits assistant.Audit, conns runs.Connectors, later laterPorts, logger *slog.Logger,
) *commands.CommandWorker {
	store := cfg.runs
	return commands.NewCommandWorker(commands.CommandWorkerPorts{
		Store: store, Runs: store, Accounts: identities, Callers: identities, Models: cfg.provider, Billing: bills, Writer: cfg.provider,
		Chat: chats, People: identities, Answers: commandAnswers(redis, cfg),
		Live: newCommandLive(pool, events), Connectors: conns, Audit: audits,
		Skills: runSkills(pool), SkillProposals: runProposals(pool, events, identities, chats.chatCore),
		Hooks: hooks.NewService(hooks.Ports{Store: assistantpostgres.NewHooks(pool, events, nil)}), Memory: later.memories,
		Search: chats, Questions: questions(later.workspace), Handbook: later.handbook, ModuleTools: later.modules,
		Slots: cfg.slots, Log: logger,
	}, cfg.limits)
}

// announceFallback tells the api, every AnnounceEvery until ctx ends,
// which provider the fallback key is of, or that there is none.
func announceFallback(redis goredis.Cmdable, cfg aiConfig, logger *slog.Logger) func(context.Context) error {
	var provider string
	if cfg.fallback != nil {
		provider = cfg.fallback.Provider
	}
	f := assistantredis.NewFallback(redis, assistantredis.FallbackKey)
	return func(ctx context.Context) error {
		return module.Every(ctx, assistantredis.AnnounceEvery, func(ctx context.Context) {
			if err := f.Announce(ctx, provider); err != nil && ctx.Err() == nil {
				logger.LogAttrs(ctx, slog.LevelWarn, "announce the fallback key", slog.Any("error", err))
			}
		})
	}
}

// laterPorts are what an answer sets for later and remembers with: the
// reminders module, the assistant's tasks, the queue that follows the
// long jobs of connectors, the memory service, and the searches an
// answer reads with.
type laterPorts struct {
	reminders tools.Reminders
	tasks     tools.Later
	queue     runs.LongJobQueue
	// memories are the channels' record and the owners' notes.
	memories tools.Memory
	// workspace embeds the questions of search_workspace; nil searches by
	// words alone.
	workspace *embeddings.Service
	// handbook answers search_handbook.
	handbook searching.Handbook
	// modules are the other modules' tools, which a revision's context
	// offers (moduletools); nil offers none.
	modules tools.ModuleTools
	// files are the conversations' workspaces, fetcher and searcher the
	// web (docs/explanation/agent-tools.md#the-workspace); nil offers none of their tools.
	files    tools.Workspace
	fetcher  tools.WebFetcher
	searcher tools.WebSearcher
	// on says whether an admin left a part of the outside work on
	// (assistant.Switches); nil leaves every one on.
	on func(part string) bool
	// spent records what a run cost on its invocation
	// (invocations.Service.Spent); nil records none.
	spent func(ctx context.Context, reply uuid.UUID, cost float64) error
}

// newLongJobs follows the long jobs of connectors in the work role: their
// status with the run side's connection, their result through the rules
// of that side.
func newLongJobs(
	pool *pgxbackend.Pool, events *outbox.Writer, later *tasks.Service, conns runs.Connectors,
	chats chatParts, callers runs.Callers, audits assistant.Audit,
) *tasks.LongJobs {
	return tasks.NewLongJobs(tasks.LongJobPorts{
		Store: later, Connectors: conns, Chat: chats, Callers: callers, Audit: audits,
		Hooks: hooks.NewService(hooks.Ports{Store: assistantpostgres.NewHooks(pool, events, nil)}),
	})
}

// runRules are the rule hooks of runs, read where a run is applied
// outside the answerer: a browser run's every request.
func runRules(pool *pgxbackend.Pool, events *outbox.Writer) runs.Hooks {
	return hooks.NewService(hooks.Ports{Store: assistantpostgres.NewHooks(pool, events, nil)})
}

// addEvaluations works evaluations on a queue of their own, one at a time,
// so they never hold the workers that answer people, and fails the runs
// of evaluations left writing every minute.
func addEvaluations(r *periodic.Registry, evaluator *feedback.Evaluator) {
	r.Queue(feedbackjobs.EvaluationQueueName, 1)
	periodic.AddWorker(r, feedbackjobs.NewEvaluationWorker(evaluator))
	r.Every(feedbackjobs.EvaluationSweepName, jobqueue.SweepEvery, func(ctx context.Context) error {
		_, err := evaluator.CloseStale(ctx)
		return err
	})
}

// newEvaluator answers the evaluations serve started: each side's answer
// is a run billed to the assistant's owner, and each one tells the
// owner's browsers through the work role's outbox.
func newEvaluator(
	pool *pgxbackend.Pool, events *outbox.Writer, cfg aiConfig, identities module.Accounts, bills *billing.Service, logger *slog.Logger,
) *feedback.Evaluator {
	return feedback.NewEvaluator(feedback.EvaluatorPorts{
		Store: assistantpostgres.NewFeedback(pool, assistantpostgres.WithOutbox(events)), People: identities,
		Runs: cfg.runs, Open: cfg.runs, Billing: bills, Writer: cfg.provider, Models: cfg.provider, Log: logger,
		Instructions: assistantpostgres.NewStore(pool),
	}, cfg.limits)
}

// newTasks is what assistants do later, on store, waking
// through chat and checking accounts with identity.
func newTasks(core module.Core, store tasks.Store) *tasks.Service {
	return tasks.NewService(store, chatsOf(core), core.Accounts())
}

// workRuns is the one store of the work role's runs: a run that ends
// tells the admins and who asked of its usage (ai_usage.changed) through
// the outbox, which the api's relay sends.
func workRuns(pool *pgxbackend.Pool, events *outbox.Writer, identities module.Accounts, logger *slog.Logger) *assistantpostgres.Store {
	return assistantpostgres.NewStore(pool, assistantpostgres.WithOutbox(events), assistantpostgres.WithAdmins(identities.Core(), logger))
}
