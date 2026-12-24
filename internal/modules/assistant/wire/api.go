// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/capabilities"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/commands"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/feedback"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/handbook"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/httpapi/moduletools"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/review"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/rules"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox/runfiles"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills/proposals"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/summaries"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tasks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/workfiles"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// settings are the module's settings in a role.
type settings struct {
	ai aiConfig
	// sandbox is where the work role runs scripts (SANDBOX_*), read there
	// alone.
	sandbox sandboxConfig
	// tasksEvery is how often the api's round wakes the due follow-ups and
	// tasks (ASSISTANT_TASKS_INTERVAL); the event rules' follow-ups keep
	// its pace.
	tasksEvery time.Duration
	// workspace is the workspaces' bounds and the web search backend
	// (AI_WORKSPACE_*, AI_WEB_SEARCH_URL), read in both roles.
	workspace workspaceConfig
}

// runKeySweepEvery is how often the api deletes the keys of runs whose
// time ended.
const runKeySweepEvery = time.Minute

// apiSettings reads what the api needs: the provider and the limits, no
// fallback key (only the work role pays with it).
func apiSettings(env *module.Env) settings {
	return settings{
		ai:         loadAIConfig(env, false),
		tasksEvery: env.Duration("ASSISTANT_TASKS_INTERVAL", tasks.DefaultInterval),
		workspace:  loadWorkspaceConfig(env),
	}
}

// apiParts are the api's services of the module.
type apiParts struct {
	assistants *assistant.Service
	commands   *commands.Commands
	billing    *billing.Service
	rules      *hooks.Service
	events     *rules.Service
	feedback   *feedback.Service
	tasks      *tasks.Service
	skills     *skills.Service
	proposals  *proposals.Service
	summaries  SummaryStore
}

// buildAPI builds the module in the api: its services on the core's,
// enqueueing what the work role answers through the core's client that
// only inserts, and what it provides.
func buildAPI(core module.Core, s settings, st APIStores) (module.Provides, error) {
	if core.RunRetention <= 0 {
		return module.Provides{}, errors.New("the core gives no run retention (module.Core)")
	}
	o, err := othersOf(core)
	if err != nil {
		return module.Provides{}, err
	}
	if err := s.ai.open(demoOf(core)); err != nil {
		return module.Provides{}, err
	}
	answers := newJobQueue()
	answers.Use(core.Insert)
	// Only the api grants a person's answer the modules' tools.
	answers.Grants, answers.GrantFor = st.Grants, s.ai.limits.StaleAnswerAfter
	told := tellChanges(core.Identity, core.Events, demoOf(core).on)
	p := apiParts{summaries: st.Summaries, billing: newBilling(st.Billing, st.Spend, core.Redis, core.AIKeys, s.ai, chatsOf(core), core.Audit, core.Logger, told)}
	p.assistants, p.commands = assistantService(core, st, s.ai, p.billing, answers)
	p.skills = told.skills(st.Skills, core.Chat, p.assistants, core.Audit, core.Logger)
	skillsService := p.skills
	// Templates apply skill parts through the service they are offered
	// (docs/explanation/templates.md), which skills build on, so the binding comes after.
	p.assistants.UseSkillParts(skills.ForTemplates{Service: skillsService})
	p.proposals = told.apiProposals(st.Proposals, skillsService, core.Audit)
	connectorService, err := module.Need[*connectors.Service](core, connectors.ModuleName)
	if err != nil {
		return module.Provides{}, err
	}
	p.rules = hooks.NewService(hooks.Ports{
		Store: st.Hooks(answers), Channels: chatsOf(core), Assistants: p.assistants, Audit: core.Audit, Demo: demoOf(core).on,
		Audience: func(ctx context.Context, scope hooks.Scope, owner uuid.UUID) ([]string, error) {
			return skillsService.Audience(ctx, skills.Scope(scope), owner)
		},
	})
	p.feedback = newFeedback(core, st.Feedback, s.ai, p.assistants, answers)
	p.events = eventRules(core, st.EventRules, s.ai, o)
	p.tasks = newTasks(core, st.Tasks)
	guide, err := newHandbook()
	if err != nil {
		return module.Provides{}, err
	}
	core.Background("assistant-tasks", module.Round(core.Logger, "assistant tasks round", s.tasksEvery, p.tasks.RunDue))
	core.Background("event-rule-follow-ups", followUps(core.Logger, p.events, s.tasksEvery))
	core.Background("run-key-sweep", module.Cleanup(sweepRunKeys(core.Logger, core.Accounts())))
	files := s.workspace.workspaces(core, st)
	core.Background("assistant-workspaces", module.Cleanup(module.Round(core.Logger, "assistant workspaces expiry", workspaceSweepEvery, files.Sweep)))
	handlers := p.handlers(core, st, connectorService, guide)
	return module.Provides{
		API:           api.AssistantPart{AssistantOperations: handlers},
		Proposals:     handlers.Proposals(),
		Status:        httpapi.Status,
		Detail:        httpapi.Detail,
		Personal:      personalPart(core, st, p, skillsService, files),
		Hears:         p.hears(core),
		SlashCommands: p.commands,
		Endpoint:      runFiles(core, st, s.workspace, files, p.rules),
		Ports:         module.Ports{Answers: answers, WorkspaceSearch: p.assistants, AuditRuns: auditRuns{st.Grants}},
		// Workflows shows its assistant steps' cost; templates checks parts by Offers;
		// invocations lists the caller's assistants; connectors manage in skills' scopes.
		RunCosts: st.Runs, Trust: p.rules, Offers: p.assistants, Copies: st.Copies,
		Agents: visible{p.assistants, handlers}, Skills: skills.ForConnectors{Service: skillsService}, Upkeep: newUpkeep(core, st, s.ai, p.billing, answers),
	}, nil
}

// hears are the events the module reacts to, each once per change and
// quick (module.Hear): the event rules fire on a message or a member,
// the summaries that cover a message go with its edit or its deletion, a
// disabled assistant leaves the command menus, and a removed connector's
// skills go with it.
func (p apiParts) hears(core module.Core) map[module.CoreEvent]module.Hear {
	forget := onIDs(func(ctx context.Context, e module.EventIDs) error {
		_, err := p.summaries.ForgetMessage(ctx, e.MessageID)
		return err
	})
	return map[module.CoreEvent]module.Hear{
		module.CoreEvent(chat.MessagePosted): onIDs(func(ctx context.Context, e module.EventIDs) error {
			return p.events.MessagePosted(ctx, e.ChannelID, e.MessageID)
		}),
		module.CoreEvent(chat.MemberAdded): onIDs(func(ctx context.Context, e module.EventIDs) error {
			if e.UserID == (uuid.UUID{}) { // a channel's members restored: no one new
				return nil
			}
			return p.events.MemberAdded(ctx, e.ChannelID, e.UserID)
		}),
		module.CoreEvent(chat.MessageEdited):  forget,
		module.CoreEvent(chat.MessageDeleted): forget,
		module.CoreEvent(identity.AccountDisabled): onIDs(func(ctx context.Context, e module.EventIDs) error {
			p.assistants.AccessEnded(ctx, e.UserID)
			return nil
		}),
		connectors.Removed: removedConnector(p.skills),
	}
}

// onIDs hears an event by the ids of its payload.
func onIDs(hear func(ctx context.Context, e module.EventIDs) error) module.Hear {
	return func(ctx context.Context, payload []byte) error {
		ids, err := module.ParseEventIDs(payload)
		if err != nil {
			return err
		}
		return hear(ctx, ids)
	}
}

// runFiles is the endpoint of the routes the work role calls for a run's
// files and key and the other modules' tools, all on the api's internal
// port (x-access internal).
func runFiles(core module.Core, st APIStores, ws workspaceConfig, files *workfiles.Service, rules *hooks.Service) *module.Endpoint {
	runs := st.Inputs
	h := runfiles.Handler(runfiles.Files{
		Inputs:  sandbox.NewScriptInputs(runs, core.Identity, core.ChatParts.Files),
		Keys:    sandbox.NewScriptKeys(runs, core.Accounts(), nil),
		Outputs: sandbox.NewRunOutputs(st.Outputs, core.Identity, core.ChatParts.Answers),
	})
	tools := moduletools.Handler(moduletools.Ports{
		Sources: moduleSources(core), Runs: st.Runs, Grants: st.Grants, Holds: core.ChatParts.Answers, Callers: core.Identity, Log: core.Logger,
		Settings: st.Settings, Rules: rules,
	})
	mux := http.NewServeMux()
	for _, p := range runfiles.Patterns {
		mux.Handle(p, h)
	}
	for _, p := range moduletools.Patterns {
		mux.Handle(p, tools)
	}
	workspaces, patterns := ws.routes(files)
	for _, p := range patterns {
		mux.Handle(p, workspaces)
	}
	return &module.Endpoint{
		Name:  "a sandbox run's files and key, the modules' assistant tools and the workspaces",
		Serve: func(module.Calls) (http.Handler, error) { return mux, nil },
	}
}

// moduleSources are the modules' assistant tools, bound late: every
// module is built by the time the api serves.
func moduleSources(core module.Core) func() []module.AssistantTools {
	return func() []module.AssistantTools {
		if core.AssistantTools == nil {
			return nil
		}
		return core.AssistantTools()
	}
}

// sweepRunKeys deletes the keys of runs whose time ended, every
// runKeySweepEvery until ctx ends.
func sweepRunKeys(logger *slog.Logger, identities module.Accounts) func(context.Context) error {
	return func(ctx context.Context) error {
		return module.Every(ctx, runKeySweepEvery, func(ctx context.Context) {
			if _, err := identities.DeleteExpiredRunKeys(ctx); err != nil && ctx.Err() == nil {
				logger.LogAttrs(ctx, slog.LevelError, "run key sweep", slog.Any("error", err))
			}
		})
	}
}

// assistantService is the assistants' service in the api, which starts
// translations through the commands it returns too: they check what they
// can as the caller, record the run and hand it to the work role, which
// answers (docs/explanation/assistants.md#who-pays, ADR 0013).
func assistantService(core module.Core, st APIStores, cfg aiConfig, bills *billing.Service, queue *jobQueue) (*assistant.Service, *commands.Commands) {
	store := st.Assistants
	answers := commandAnswers(core.Redis, cfg)
	cmds := commands.NewCommands(commands.CommandPorts{
		Store: store, Runs: st.Runs, Accounts: core.Accounts(), Models: cfg.provider, Billing: bills,
		Chat: chatsOf(core), People: core.Accounts(), Log: core.Logger, Answers: answers, Queue: queue, ModuleTools: moduletools.Local(moduleSources(core)),
	}, cfg.limits)
	return assistant.NewService(store, core.Accounts(), cfg.provider, bills, assistant.WithAudit(core.Audit),
		assistant.WithMenus(menus(core)), assistant.WithCommandAnswers(answers),
		assistant.WithTranslator(cmds), assistant.WithReviser(cmds), assistant.WithAnswerStopper(core.ChatParts.Answers),
		assistant.WithSkillFormat(skillFormat),
		assistant.WithWorkspaceSearch(workspaceSearch(core.Redis, cfg, bills, chatsOf(core), queue))), cmds
}

// menus tells browsers that the assistants' commands may have changed,
// waking the relay.
func menus(core module.Core) commandLive {
	return newCommandLive(core.Pool, core.Events)
}

// newFeedback is the ratings of answers and the evaluations of
// assistants, whose changes go through the outbox; queue hands the
// evaluations to the work role.
func newFeedback(core module.Core, store feedback.Store, cfg aiConfig, assistants *assistant.Service, queue feedback.Queue) *feedback.Service {
	return feedback.NewService(feedback.Ports{
		Store: store, Assistants: assistants, Messages: chatsOf(core), People: core.Accounts(),
		Models: cfg.provider, Queue: queue, Audit: core.Audit, EvaluationsPerHour: cfg.limits.EvaluationsPerHour,
	})
}

// eventRules are the channels' event rules the upgrade has not copied into
// workflows yet: fired on chat's events, their follow-ups reminded through
// the reminders module.
func eventRules(core module.Core, store rules.Store, cfg aiConfig, o others) *rules.Service {
	return rules.NewService(rules.Ports{
		Store: store, Chat: chatsOf(core), Accounts: core.Identity,
		Record: o.memories, Reminders: o.reminders, Logger: core.Logger,
	}, cfg.limits.EventRuleRunsPerHour)
}

// followUps runs the event rules' follow-ups at start and every interval
// until ctx ends. Every api instance runs it; a firing is recorded once,
// so two instances remind a person once.
func followUps(logger *slog.Logger, events *rules.Service, every time.Duration) func(context.Context) error {
	return func(ctx context.Context) error {
		return module.Every(ctx, every, func(ctx context.Context) {
			if err := events.FollowUps(ctx); err != nil && ctx.Err() == nil {
				logger.LogAttrs(ctx, slog.LevelError, "event rule follow-ups", slog.Any("error", err))
			}
		})
	}
}

// handlers answer the module's operations on its parts, and its
// proposals (Provides.Proposals).
func (p apiParts) handlers(core module.Core, st APIStores, connectorService *connectors.Service, guide *handbook.Service) *httpapi.Handlers {
	return httpapi.NewHandlers(p.assistants, httpapi.Parts{
		Billing: p.billing, Skills: p.skills, Proposals: p.proposals, Hooks: p.rules, Feedback: p.feedback, Events: p.events,
		Summaries: summaries.NewService(st.Summaries, core.Audit), Tasks: p.tasks, Handbook: guide,
		Review: review.NewService(st.Previews, core.Chat, core.ChatParts.Answers, core.Audit),
		Capabilities: capabilities.NewService(capabilities.Ports{
			Assistants: p.assistants, Channels: chatsOf(core), People: core.Accounts(), Skills: p.skills, Hooks: p.rules, Connectors: connectorService,
		}),
		Runtimes: core.Runtimes(),
	})
}
