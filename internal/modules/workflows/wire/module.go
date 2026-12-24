// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the workflows module's composition root
// (docs/adr/0018-feature-modules.md): it builds the service on its store,
// the chat service and identity, the runs on River's queue workflows in
// the api, the round that wakes waiting runs and fires schedules, and the
// chat events the triggers hear, and returns the operations and the
// module's personal data. Only the module list in internal/app imports it.
package wire

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/crypto/v2/envelope"
	"github.com/bds421/rho-kit/data/queue/riverqueue/v2/periodic"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/answers"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/forms"
	"github.com/data-insights-ai/aiyori/internal/chat/history"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/copies"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/jobs"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/orphans"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/owntask"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/triggers"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/workspace"
)

// Name is the module's name: its schema, fragment and kill switch.
const Name = workflows.ModuleName

// roundEvery is how often each api replica wakes the runs whose wait
// ended and fires the schedules that are due; a schedule's times are
// minutes, so a run starts within this of its time.
const roundEvery = 30 * time.Second

// copyEvery is how often each api replica copies what is not copied yet
// into workflows: once at start does the upgrade; the later rounds find
// only what the release before added after a rollback.
const copyEvery = 10 * time.Minute

// orphansEvery is how often each api replica looks for workflows whose
// owner lost their access where no event said so (PauseOrphaned).
const orphansEvery = 15 * time.Minute

// cursorPurpose binds the admins' overview's page cursors to their use
// under SECRETS_KEK; a rotation only makes an open page start over.
const cursorPurpose = "aiyori/workflows-overview-cursor"

// Module is the workflows module on its PostgreSQL store.
func Module() module.Module {
	return On(func(core module.Core, queue *jobs.Queue) workflows.Store {
		return postgres.NewStore(core.Pool, core.Events, queue, core.Audit)
	})
}

// On is the module on the store newStore builds; wiretest passes the
// in-memory one.
func On(newStore func(module.Core, *jobs.Queue) workflows.Store) module.Module {
	return module.Module{
		Name:   Name,
		Schema: &module.Schema{Migrations: postgres.Migrations(), Rights: postgres.Rights()},
		// The steps propose entries to a channel's record and remind people.
		// Its webhook triggers and calls go through integrations; a trigger
		// reads documents.
		Needs: []string{memory.ModuleName, reminders.ModuleName, integrations.ModuleName, documents.ModuleName},
		Configure: func(env *module.Env) module.Build {
			ceilings := loadCeilings(env)
			return func(core module.Core) (module.Provides, error) {
				queue := &jobs.Queue{}
				return build(core, newStore(core, queue), queue, ceilings)
			}
		},
	}
}

func build(core module.Core, store workflows.Store, queue *jobs.Queue, ceilings workflows.Limits) (module.Provides, error) {
	n, err := needsOf(core)
	if err != nil {
		return module.Provides{}, err
	}
	// Each change of a workflow the upgrade copied sets its source at once
	// (docs/explanation/workflows.md, "Rollback widens nothing").
	copier := copier(core, store, n.calls)
	retiring := copies.Retiring{Store: store, Copies: copier, Logger: core.Logger}
	store = retiring
	spaces, places := labels(core, store)
	s := workflows.NewService(workflows.Ports{
		Store: store, Chat: core.Chat, Workspaces: spaces, Accounts: core.Accounts(), Audit: core.Audit, Ceilings: ceilings,
		Cursors: envelope.NewBox(core.Secrets, cursorPurpose), OtherCommands: otherCommands(core),
		Integrations: copies.Rotating{Integrations: n.calls, Retiring: retiring},
		Held:         held(core),
	})
	// Each attempt of a call asks whether the workflow may still reach an
	// internal host; integrations cannot need this module, which needs it.
	n.calls.UseWorkflowPrivileges(s)
	// A copied webhook's source reaches internal hosts only while its
	// workflow may.
	copier.UsePrivileges(s)
	r := runs.NewService(runs.Ports{
		Store: store, Definitions: s, Labels: places,
		Calls: n.calls,
		Chat: chats{
			core.Chat, core.ChatParts.Messages, core.ChatParts.Channels, core.ChatParts.Forms, core.ChatParts.Wake, core.ChatParts.Answers,
			core.ChatParts.History,
		},
		Accounts: core.Accounts(), Audit: core.Audit, Reminders: n.reminders, Record: n.record, Entries: n.record, Documents: n.documents,
		Logger: core.Logger, Held: held(core),
		// What its agent steps cost, as the core hands it on from the
		// assistant module; nil without it, so a run costs nothing.
		Costs: core.RunCosts,
		// A command that works everywhere is an invocation of its account,
		// as the registered command it was copied from (ADR 0040).
		Invocations: n.calls,
	})
	// A copied incoming webhook's old URL posts through its workflow in the
	// request, as integrations cannot need this module either.
	n.calls.UseWorkflowPosts(r)
	started := triggers.New(r)
	lost := &orphans.Service{Store: store, Definitions: s, Runs: r, Chat: core.Chat}
	rounds(core, r, started, lost, copier)
	handlers := httpapi.NewHandlers(s, r)
	return module.Provides{
		API:       api.WorkflowsPart{WorkflowsOperations: handlers},
		Proposals: handlers.Proposals(),
		Status:    httpapi.Status,
		Detail:    httpapi.Detail,
		Types:     httpapi.Types,
		Type:      httpapi.Type,
		Personal:  httpapi.Personal(s, r),
		// The templates module checks its workflow parts with the catalog.
		Offers: s,
		// A person's own assistant sets up their own workflow on a schedule.
		AssistantTools: owntask.Source{Workflows: s, Accounts: core.Accounts(), Channels: core.Chat},
		Jobs: []module.Jobs{{
			Queue: jobs.QueueName, MaxWorkers: 4, Use: queue.Use,
			Register: func(reg *periodic.Registry) { jobs.AddWorker(reg, r) },
		}},
		Hears: hears(s, r, started, lost),
		// A workflow whose trigger is a command is the channel's slash
		// command; the integrations module lists and runs it.
		SlashCommands: r.Commands(),
	}, nil
}

// needs are the services of the modules it needs.
type needs struct {
	reminders *reminders.Service
	record    *memory.Service
	calls     *integrations.Service
	documents *documents.Service
}

func needsOf(core module.Core) (needs, error) {
	var n needs
	var errs [4]error
	n.reminders, errs[0] = module.Need[*reminders.Service](core, reminders.ModuleName)
	n.record, errs[1] = module.Need[*memory.Service](core, memory.ModuleName)
	n.calls, errs[2] = module.Need[*integrations.Service](core, integrations.ModuleName)
	n.documents, errs[3] = module.Need[*documents.Service](core, documents.ModuleName)
	return n, errors.Join(errs[:]...)
}

// rounds are what each api replica looks after without an event.
func rounds(core module.Core, r *runs.Service, started *triggers.Service, lost *orphans.Service, copier *copies.Service) {
	if core.Background == nil {
		return
	}
	core.Background("workflows", module.Round(core.Logger, "workflows round", roundEvery, func(ctx context.Context) (int, error) {
		return 0, errors.Join(started.Round(ctx), r.Round(ctx))
	}))
	core.Background("workflows-orphans", module.Round(core.Logger, "workflows orphans round", orphansEvery, lost.PauseOrphaned))
	// The upgrade's copy of integrations, event rules and recurring
	// tasks: at start, and again for what a rollback's release added.
	core.Background("workflows-copies", module.Round(core.Logger, "workflows copies", copyEvery, copier.Copy))
}

// hears are the events that start runs and wake the steps that wait.
func hears(s *workflows.Service, r *runs.Service, started *triggers.Service, lost *orphans.Service) map[module.CoreEvent]module.Hear {
	return map[module.CoreEvent]module.Hear{
		module.CoreEvent(chat.MessagePosted): onIDs(func(ctx context.Context, e module.EventIDs) error {
			return started.MessagePosted(ctx, e.ChannelID, e.MessageID)
		}),
		// An answer to an ask's buttons wakes the run that waits for it; one
		// to a webhook message's goes to its post step's action URL, and one
		// to a form or a post's buttons starts the form trigger's runs and
		// ends the repeat step that waits for it.
		module.CoreEvent(chat.InteractionAnswered): onIDs(func(ctx context.Context, e module.EventIDs) error {
			return errors.Join(r.Answered(ctx, e.MessageID), r.Pressed(ctx, e.MessageID),
				r.AnsweredAction(ctx, e.MessageID, e.UserID), started.FormAnswered(ctx, e.MessageID, e.UserID))
		}),
		// A deleted poll ends the poll step that waits on it.
		module.CoreEvent(chat.MessageDeleted): onIDs(func(ctx context.Context, e module.EventIDs) error {
			return r.MessageDeleted(ctx, e.MessageID)
		}),
		// A poll that closed wakes the run whose poll step waits on it.
		module.CoreEvent(chat.PollClosed): onIDs(func(ctx context.Context, e module.EventIDs) error {
			return errors.Join(r.PollClosed(ctx, e.MessageID), started.PollEnded(ctx, e.ChannelID, e.MessageID))
		}),
		// An answer that closed wakes the run whose agent step waits on it.
		module.CoreEvent(chat.AnswerUpdated): onIDs(func(ctx context.Context, e module.EventIDs) error {
			return r.AnswerChanged(ctx, e.MessageID)
		}),
		// A person's decision on a proposal wakes the run whose record step
		// waits on it, by the proposal's message.
		module.CoreEvent(memory.EntryDecided): onIDs(func(ctx context.Context, e module.EventIDs) error {
			return r.Decided(ctx, e.MessageID)
		}),
		// A webhook trigger's body starts runs; a call that ended wakes its
		// step.
		module.CoreEvent(integrations.WebhookReceived): onPayload(func(ctx context.Context, e integrationIDs) error {
			return started.WebhookReceived(ctx, e.WorkflowID, e.ReceivedID)
		}),
		module.CoreEvent(integrations.CallSettled): onPayload(func(ctx context.Context, e integrationIDs) error {
			return r.Delivered(ctx, e.DeliveryID)
		}),
		// An entry of a channel's record written, changed, confirmed or
		// done starts the runs of the recordChanged triggers there.
		module.CoreEvent(memory.EntriesChanged): func(ctx context.Context, payload []byte) error {
			var e struct {
				ChannelID uuid.UUID `json:"channelId"`
				EntryID   uuid.UUID `json:"entryId"`
				Change    string    `json:"change"`
			}
			if err := json.Unmarshal(payload, &e); err != nil {
				return fmt.Errorf("%s: %w", memory.EntriesChanged, err)
			}
			return started.EntryChanged(ctx, e.ChannelID, e.EntryID, e.Change)
		},
		// A version of a document kept starts those on its update.
		documents.DocumentSaved: onPayload(started.DocumentSaved),
		// An owner disabled, or gone from the channel, pauses their
		// workflows there.
		module.CoreEvent(identity.AccountDisabled): onIDs(func(ctx context.Context, e module.EventIDs) error {
			return lost.OwnerDisabled(ctx, e.UserID)
		}),
		module.CoreEvent(chat.MemberRemoved): onIDs(func(ctx context.Context, e module.EventIDs) error {
			return lost.OwnerLeft(ctx, e.ChannelID, e.UserID)
		}),
		module.CoreEvent(chat.MemberAdded): onIDs(func(ctx context.Context, e module.EventIDs) error {
			return started.MemberAdded(ctx, e.ChannelID, e.UserID)
		}),
		// A label that came off a channel, or the channel archived, takes
		// a workspace workflow's account out of it once its runs there
		// ended; a label on or off brings or takes its command there.
		module.CoreEvent(chat.ChannelLabelsChanged): onIDs(func(ctx context.Context, e module.EventIDs) error {
			return errors.Join(r.PlaceChanged(ctx, e.ChannelID), s.LabelsChanged(ctx))
		}),
		module.CoreEvent(chat.ChannelUpdated): onIDs(func(ctx context.Context, e module.EventIDs) error {
			return r.PlaceChanged(ctx, e.ChannelID)
		}),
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

// chat's core and parts under names of their own, so chats can embed
// them side by side.
type (
	chatCore     = chat.Service
	messagesPart = messages.Service
	channelsPart = channels.Service
	formsPart    = forms.Service
	wakePart     = wake.Service
	answersPart  = answers.Service
	historyPart  = history.Service
)

// chats is chat's core with the parts the runs use: their runs.Chat port.
type chats struct {
	*chatCore
	*messagesPart
	*channelsPart
	*formsPart
	*wakePart
	*answersPart
	*historyPart
}

// labels are the workspace workflows' part and the runs' labels, both on
// chat's labels, which place them; without chat's part there are none.
func labels(core module.Core, store workflows.Store) (workflows.Workspaces, runs.Labels) {
	l := core.ChatParts.Labels
	if l == nil {
		return nil, nil
	}
	return workspace.New(workspace.Ports{Store: store, Labels: l, Accounts: core.Accounts()}), l
}

// otherCommands are the names of the other modules' slash commands, the
// integrations' registered ones among them, which the menu lists before
// a workflow's; the built-in ones the service knows itself. The sources
// are bound late (Core.SlashCommands), so they are asked at each save.
func otherCommands(core module.Core) func(ctx context.Context) ([]string, error) {
	return func(ctx context.Context) ([]string, error) {
		if core.SlashCommands == nil {
			return nil, nil
		}
		var out []string
		for _, src := range core.SlashCommands() {
			if _, own := src.(runs.Commands); own {
				continue
			}
			names, err := src.Names(ctx)
			if err != nil {
				return nil, err
			}
			out = append(out, names...)
		}
		return out, nil
	}
}

// held is chat's reading of the legal holds, when chat's records are
// wired; without it no run data expires.
func held(core module.Core) workflows.Holds {
	if core.ChatParts.Records == nil {
		return nil
	}
	return core.ChatParts.Records.HeldScope
}

// loadCeilings reads the operator's ceilings on the policy's limits
// (docs/explanation/workflows.md, "Limits"): they protect the server, and no policy passes them.
// The shortest interval's is a floor no policy goes below.
func loadCeilings(env *module.Env) workflows.Limits {
	d := workflows.DefaultCeilings
	c := workflows.Limits{
		WorkflowsPerChannel: env.PositiveInt("WORKFLOWS_MAX_PER_CHANNEL", d.WorkflowsPerChannel),
		RunsPerHour:         env.PositiveInt("WORKFLOWS_MAX_RUNS_PER_HOUR", d.RunsPerHour),
		RunsAtOnce:          env.PositiveInt("WORKFLOWS_MAX_RUNS_AT_ONCE", d.RunsAtOnce),
		FailuresBeforePause: env.PositiveInt("WORKFLOWS_MAX_FAILURES_BEFORE_PAUSE", d.FailuresBeforePause),
		RunDepth:            env.PositiveInt("WORKFLOWS_MAX_RUN_DEPTH", d.RunDepth),
		StepsPerDefinition:  env.PositiveInt("WORKFLOWS_MAX_STEPS", d.StepsPerDefinition),
		BranchesPerParallel: env.PositiveInt("WORKFLOWS_MAX_BRANCHES", d.BranchesPerParallel),
		MinIntervalMinutes:  env.PositiveInt("WORKFLOWS_MIN_INTERVAL_MINUTES", d.MinIntervalMinutes),
		DataPerRun:          env.PositiveInt("WORKFLOWS_MAX_DATA_PER_RUN", d.DataPerRun),
	}
	if err := c.CheckCeilings(); err != nil {
		env.Fail(err)
	}
	return c
}

// integrationIDs are the ids of integrations' events for workflows.
type integrationIDs struct {
	WorkflowID uuid.UUID `json:"workflowId"`
	ReceivedID uuid.UUID `json:"receivedId"`
	DeliveryID uuid.UUID `json:"deliveryId"`
}

// onPayload hears a module's event by its payload.
func onPayload[T any](hear func(ctx context.Context, e T) error) module.Hear {
	return func(ctx context.Context, payload []byte) error {
		var e T
		if err := json.Unmarshal(payload, &e); err != nil {
			return fmt.Errorf("workflows: read an event: %w", err)
		}
		return hear(ctx, e)
	}
}

// copier is the upgrade's copy of webhooks, event rules and recurring
// tasks into workflows (ADR 0037), as each api replica runs it.
func copier(core module.Core, store workflows.Store, hooks *integrations.Service) *copies.Service {
	return copies.NewService(copies.Ports{
		Store: store, Webhooks: hooks, Rules: core.Copies, Accounts: core.Accounts(), Directs: core.ChatParts.Channels, Channels: core.Chat, Audit: core.Audit,
		Now: time.Now,
	})
}
