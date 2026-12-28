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
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/copies"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/jobs"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/orphans"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/owntask"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/proposing"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/triggers"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/upkeep"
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

// draftsEvery is how often each api replica deletes the drafts that waited
// too long.
const draftsEvery = time.Hour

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
		Name:     Name,
		Schema:   &module.Schema{Migrations: postgres.Migrations(), Rights: postgres.Rights()},
		MCPTools: httpapi.MCPTools(),
		// The steps propose entries to a channel's record and remind people.
		// Its webhook triggers and calls go through integrations; a trigger
		// reads documents; a step calls a connector's tool or fills a data set or
		// asks an agent that runs outside.
		Needs: []string{
			memory.ModuleName, reminders.ModuleName, integrations.ModuleName, documents.ModuleName, connectors.ModuleName, datasets.ModuleName,
			invocations.ModuleName,
		},
		Configure: func(env *module.Env) module.Build {
			ceilings := loadCeilings(env)
			return func(core module.Core) (module.Provides, error) {
				queue := &jobs.Queue{}
				return build(core, newStore(core, queue), queue, ceilings)
			}
		},
		JobKinds: func(r *periodic.Registry) { jobs.AddWorker(r, nil) },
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
		Store: store, Chat: core.Chat, Workspaces: spaces, Accounts: core.Accounts(), Agents: n.agents, Audit: core.Audit, Ceilings: ceilings,
		Cursors: envelope.NewBox(core.Secrets, cursorPurpose), OtherCommands: otherCommands(core),
		Integrations: copies.Rotating{Integrations: n.calls, Retiring: retiring},
		Connectors:   n.tools, DataSets: n.dataSets, Documents: n.documents,
		Messages: material{core.Chat, core.ChatParts.Messages},
		Held:     held(core),
	})
	// Each attempt of a call asks whether the workflow may still reach an
	// internal host; integrations cannot need this module, which needs it.
	n.calls.UseWorkflowPrivileges(s)
	// A copied webhook's source reaches internal hosts only while its
	// workflow may.
	copier.UsePrivileges(s)
	r := runs.NewService(runs.Ports{
		Store: store, Definitions: s, Labels: places,
		Calls: n.calls, Connectors: n.tools, Trust: core.Trust, Public: core.PublicURL,
		Chat: chats{
			core.Chat, core.ChatParts.Messages, core.ChatParts.Channels, core.ChatParts.Forms, core.ChatParts.Wake, core.ChatParts.Answers,
			core.ChatParts.History,
		},
		Accounts: core.Accounts(), Audit: core.Audit, Reminders: n.reminders, Record: n.record, Entries: n.record, Documents: n.documents, Upkeep: core.Upkeep,
		Logger: core.Logger, Held: held(core),
		// What its agent steps cost, as the core hands it on from the
		// assistant module; nil without it, so a run costs nothing.
		Costs: core.RunCosts, DataSets: n.dataSets,
		// A command that works everywhere is an invocation of its account,
		// as the registered command it was copied from (ADR 0040).
		Invocations:   n.calls,
		OutsideAgents: n.agents,
	})
	// datasets cannot need this module, which needs it.
	n.dataSets.UseWorkflows(fillers{store, s, r})
	// A copied incoming webhook's old URL posts through its workflow in the
	// request, as integrations cannot need this module either.
	n.calls.UseWorkflowPosts(r)
	started := triggers.New(r)
	lost := &orphans.Service{Store: store, Definitions: s, Runs: r, Chat: core.Chat}
	rounds(core, s, r, started, lost, copier)
	handlers := httpapi.NewHandlers(s, r, upkeep.New(s, core.Upkeep))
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
		// The digest in documents.
		LiveBlocks: upkeep.LiveBlocks(),
		// A person's own assistant sets up their own workflow on a schedule;
		// any assistant proposes one to the person who asks.
		AssistantTools: module.AssistantToolSources{
			owntask.Source{Workflows: s, Accounts: core.Accounts(), Channels: core.Chat},
			proposing.Source{Workflows: s, Accounts: core.Accounts(), Connectors: n.tools, Public: core.PublicURL},
		},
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

// rounds are what each api replica looks after without an event.
func rounds(core module.Core, s *workflows.Service, r *runs.Service, started *triggers.Service, lost *orphans.Service, copier *copies.Service) {
	if core.Background == nil {
		return
	}
	core.Background("workflows", module.Round(core.Logger, "workflows round", roundEvery, func(ctx context.Context) (int, error) {
		return 0, errors.Join(started.Round(ctx), r.Round(ctx))
	}))
	core.Background("workflows-orphans", module.Round(core.Logger, "workflows orphans round", orphansEvery, lost.PauseOrphaned))
	// A draft nobody enabled is deleted after workflows.DraftDays.
	core.Background("workflows-drafts", module.Round(core.Logger, "workflows drafts round", draftsEvery, s.ExpireDrafts))
	// The upgrade's copy of integrations, event rules and recurring
	// tasks: at start, and again for what a rollback's release added.
	core.Background("workflows-copies", module.Round(core.Logger, "workflows copies", copyEvery, copier.Copy))
}

// hears are the events that start runs and wake the steps that wait.
func hears(s *workflows.Service, r *runs.Service, started *triggers.Service, lost *orphans.Service) map[module.CoreEvent]module.Hear {
	return map[module.CoreEvent]module.Hear{
		// A new message starts the runs of the message triggers, and one of an
		// agent that runs outside may be the answer a run waits for.
		module.CoreEvent(chat.MessagePosted): onPayload(func(ctx context.Context, e postedIDs) error {
			return errors.Join(started.MessagePosted(ctx, e.ChannelID, e.MessageID),
				r.AgentAnswered(ctx, invocations.Posted{Agent: e.UserID, Channel: e.ChannelID, Thread: e.ThreadRootID, Message: e.MessageID}))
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
		connectors.CallSettled: callSettled(r),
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

// material reads the messages an assistant's run read (foreign.Chat).
type material struct {
	*chatCore
	*messagesPart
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

// held is chat's reading of the legal holds, when chat's records are
// wired; without it no run data expires.
func held(core module.Core) workflows.Holds {
	if core.ChatParts.Records == nil {
		return nil
	}
	return core.ChatParts.Records.HeldScope
}

// integrationIDs are the ids of integrations' events for workflows.
type integrationIDs struct {
	WorkflowID uuid.UUID `json:"workflowId"`
	ReceivedID uuid.UUID `json:"receivedId"`
	DeliveryID uuid.UUID `json:"deliveryId"`
}

// postedIDs are the ids of a new message's event.
type postedIDs struct {
	module.EventIDs
	ThreadRootID uuid.UUID `json:"threadRootId"`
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
