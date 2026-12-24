// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the datasets module's composition root
// (docs/adr/0018-feature-modules.md): it builds the service on its store,
// chat, the legal holds, the connectors' tools and the audit log, and
// returns its operations, proposals, personal data, its part of a hold's
// export, the live block `data` and the assistants' tool. Only the module list in internal/app
// imports it.
package wire

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets/internal/assistanttool"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets/internal/postgres"
)

// Name is the module's name: its schema and fragment.
const Name = datasets.ModuleName

// Module is the data sets, on the module's schema.
func Module() module.Module {
	return On(func(core module.Core) datasets.Store { return postgres.NewStore(core.Pool, core.Events) })
}

// On is the module on the store newStore builds; wiretest passes its
// in-memory one.
func On(newStore func(module.Core) datasets.Store) module.Module {
	return module.Module{
		Name:   Name,
		Schema: &module.Schema{Migrations: postgres.Migrations(), Rights: postgres.Rights()},
		// A data set of the setting own calls its readers' connections.
		Needs:  []string{connectors.ModuleName},
		Limits: []module.Limit{{Name: datasets.SourceLimiter, Count: datasets.SourceCallsPerMinute, Window: time.Minute}},
		Configure: func(env *module.Env) module.Build {
			d := datasets.DefaultCeilings
			ceilings := datasets.Limits{
				PerChannel:      env.PositiveInt("DATASETS_MAX_PER_CHANNEL", d.PerChannel),
				Rows:            env.PositiveInt("DATASETS_MAX_ROWS", d.Rows),
				WritesPerMinute: env.PositiveInt("DATASETS_MAX_WRITES_PER_MINUTE", d.WritesPerMinute),
			}
			return func(core module.Core) (module.Provides, error) { return build(core, newStore(core), ceilings) }
		},
	}
}

func build(core module.Core, store datasets.Store, ceilings datasets.Limits) (module.Provides, error) {
	connections, err := module.Need[*connectors.Service](core, connectors.ModuleName)
	if err != nil {
		return module.Provides{}, err
	}
	limiter, err := core.LimiterOf(datasets.SourceLimiter)
	if err != nil {
		return module.Provides{}, err
	}
	var calls datasets.Limiter
	if limiter != nil { // a nil module.Limiter would be a limiter that is set
		calls = limiter
	}
	opts := []datasets.Option{
		datasets.WithCeilings(ceilings), datasets.WithSources(connections.BuiltinTools(), calls),
		datasets.WithDemo(core.Identity != nil && core.Identity.Demo()),
	}
	if core.ChatParts.Records != nil {
		opts = append(opts, datasets.WithHolds(core.ChatParts.Records))
	}
	service := datasets.NewService(store, chats{core.Chat, core.ChatParts.Messages}, core.Accounts(), core.Audit, opts...)
	out := module.Provides{
		API:       api.DatasetsPart{DatasetsOperations: httpapi.NewHandlers(service)},
		Proposals: httpapi.NewProposals(service),
		Status:    httpapi.Status,
		Types:     httpapi.Types,
		Type:      httpapi.Type,
		Detail:    httpapi.Detail,
		Personal:  httpapi.Personal(service, erasures(core)),
		// The workflows module's dataset step fills them.
		Offers:         service,
		LiveBlocks:     []module.LiveBlock{datasets.LiveBlock()},
		AssistantTools: assistanttool.Source{DataSets: service, Accounts: core.Accounts(), Chat: core.Chat},
	}
	if core.ChatParts.Records != nil {
		out.Held = httpapi.NewHeld(service, core.ChatParts.Records)
	}
	return out, nil
}

// erasures tells the retention sweep which accounts are erased; nil
// without identity's records, and the sweep then fails rather than keep
// the names of erased accounts unnoticed.
func erasures(core module.Core) identity.Erasures {
	if core.IdentityParts.Records == nil {
		return nil
	}
	return core.IdentityParts.Records
}

// chats is chat's core with the part that knows who may post: the
// module's datasets.Chat port.
type chats struct {
	*chat.Service
	messages *messages.Service
}

// CanPost implements datasets.Chat.
func (c chats) CanPost(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) error {
	return c.messages.CanPost(ctx, channelID, in)
}
