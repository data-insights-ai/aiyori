// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the scheduled messages module's composition root
// (docs/adr/0018-feature-modules.md): it reads SCHEDULED_MESSAGES_INTERVAL,
// builds the service on its store, the chat service and identity, runs the
// round that sends the due messages in the api and answers the summary
// with the drafts and reminders modules it needs.
package wire

import (
	"errors"
	"time"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages/internal/postgres"
)

// Name is the module's name: its schema and its fragment.
const Name = scheduledmessages.ModuleName

// Module is the scheduled messages module on its PostgreSQL store.
func Module() module.Module {
	return On(func(core module.Core) scheduledmessages.Store {
		return postgres.NewStore(core.Pool, core.Events)
	})
}

// On is the module on the store newStore builds; wiretest passes the
// in-memory one.
func On(newStore func(module.Core) scheduledmessages.Store) module.Module {
	return module.Module{
		Name:   Name,
		Schema: &module.Schema{Migrations: postgres.Migrations(), Rights: postgres.Rights()},
		Needs:  []string{drafts.ModuleName, reminders.ModuleName},
		Configure: func(env *module.Env) module.Build {
			every := env.Duration("SCHEDULED_MESSAGES_INTERVAL", scheduledmessages.DefaultInterval)
			return func(core module.Core) (module.Provides, error) { return build(core, newStore(core), every) }
		},
	}
}

func build(core module.Core, store scheduledmessages.Store, every time.Duration) (module.Provides, error) {
	d, err := module.Need[*drafts.Service](core, drafts.ModuleName)
	if err != nil {
		return module.Provides{}, err
	}
	r, err := module.Need[*reminders.Service](core, reminders.ModuleName)
	if err != nil {
		return module.Provides{}, err
	}
	var opts []scheduledmessages.Option
	if core.Audit != nil {
		opts = append(opts, scheduledmessages.WithAudit(core.Audit))
	}
	s := scheduledmessages.NewService(store, core.ChatParts.Messages, core.ChatParts.Files, core.Accounts(), opts...)
	if core.Message == nil {
		return module.Provides{}, errors.New("no view of a message (module.Core.Message)")
	}
	if core.Background != nil {
		core.Background("scheduled-messages", module.Round(core.Logger, "scheduled messages round", every, s.Round))
	}
	h := httpapi.NewHandlers(s, d, r, core.Message)
	return module.Provides{
		API:       api.ScheduledmessagesPart{ScheduledmessagesOperations: h},
		Status:    httpapi.Status,
		Detail:    httpapi.Detail,
		Personal:  httpapi.Personal(s),
		Proposals: h.Proposals(),
	}, nil
}
