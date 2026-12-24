// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the memory module's composition root
// (docs/adr/0018-feature-modules.md): it builds the service on its store,
// chat, identity and the reminders module, and returns what
// the module provides to the core: its operations, its personal data,
// its hearing of deleted messages and closed polls, and the service the assistant module
// calls, in the api and in the work role. Only the module list in internal/app imports it.
package wire

import (
	"context"
	"log/slog"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/internal/notes"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/internal/record"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
)

// Name is the module's name: its schema and fragment.
const Name = memory.ModuleName

// Module is the channels' records and the assistants' notes, on the
// module's schema.
func Module() module.Module {
	return On(func(core module.Core) memory.Store {
		return postgres.NewStore(core.Pool, core.Events)
	})
}

// On is the module on the store newStore builds for a role; wiretest
// passes its in-memory one.
func On(newStore func(module.Core) memory.Store) module.Module {
	return module.Module{
		Name:   Name,
		Schema: &module.Schema{Migrations: postgres.Migrations(), Rights: postgres.Rights()},
		Needs:  []string{reminders.ModuleName},
		Configure: func(*module.Env) module.Build {
			return func(core module.Core) (module.Provides, error) { return build(core, newStore(core)) }
		},
		// Assistants' runs in the work role read the record and their owners'
		// notes and propose entries, which people confirm in the api.
		Work: func(*module.Env) module.WorkBuild {
			return func(core module.Core) (module.Work, error) {
				s, err := service(core, newStore(core))
				return module.Work{Offers: s.Service, Texts: s.record}, err
			}
		},
	}
}

// build is the module in the api.
func build(core module.Core, store memory.Store) (module.Provides, error) {
	p, err := service(core, store)
	if err != nil {
		return module.Provides{}, err
	}
	handlers := httpapi.NewHandlers(p.record, p.notes, core.Runtimes())
	var held module.Held
	if core.ChatParts.Records != nil {
		held = record.NewHeld(p.Service, core.ChatParts.Records)
	}
	return module.Provides{
		Held:       held,
		LiveBlocks: record.LiveBlocks(),
		API:        api.MemoryPart{MemoryOperations: handlers},
		Proposals:  handlers.Proposals(),
		Status:     httpapi.Status,
		Detail:     httpapi.Detail,
		Personal:   httpapi.Personal(p.Service, core.Logger, identityOf(core)),
		Hears:      hears(p, core.Logger),
		// The workflows module wakes an entry step that waits on a
		// proposal when a person decides it, and starts the runs of its
		// recordChanged trigger on an entry's change.
		Emits: map[module.CoreEvent]string{
			memory.EntryDecided: identity.ServerTopic, module.CoreEvent(memory.EntriesChanged): "channel",
		},
		Offers: p.Service,
		Texts:  p.record,
	}, nil
}

// service is the module's service on the role's core, reminding action
// items' owners through the reminders module, without whose service it
// fails; on a demo instance a person changes only the entries proposed by
// or for them.
func service(core module.Core, store memory.Store) (parts, error) {
	reminders, err := module.Need[*reminders.Service](core, reminders.ModuleName)
	if err != nil {
		return parts{}, err
	}
	var opts []memory.Option
	if core.ChatParts.Records != nil {
		opts = append(opts, memory.WithHolds(core.ChatParts.Records))
	}
	if core.Identity != nil && core.Identity.Demo() {
		opts = append(opts, memory.WithDemo())
	}
	s := memory.NewService(store, chatsOf(core), core.Accounts(), reminders, opts...)
	p := parts{Service: s, record: record.NewService(s), notes: notes.NewService(s)}
	s.Use(p.record)
	return p, nil
}

// parts are the facade, which other modules call, and the record and
// notes on it; the facade answers the record's calls with the record.
type parts struct {
	*memory.Service
	record *record.Service
	notes  *notes.Service
}

// hears forgets a deleted message (message.deleted): its proposals go,
// its confirmed entries stay unlinked. Forgetting twice changes nothing.
// A closed poll (poll.closed) adds its decision to the record, once.
func hears(p parts, logger *slog.Logger) map[module.CoreEvent]module.Hear {
	return map[module.CoreEvent]module.Hear{
		module.CoreEvent(chat.MessageDeleted): func(ctx context.Context, payload []byte) error {
			ids, err := module.ParseEventIDs(payload)
			if err != nil {
				return err
			}
			return p.ForgetMessage(ctx, ids.MessageID)
		},
		module.CoreEvent(chat.PollClosed): pollClosed(logger, p.record.PollClosed),
	}
}

// identityOf is identity's records service, which tells the retention
// sweep which accounts are erased; nil without it, and the sweep then
// fails rather than keep the names of erased accounts unnoticed.
func identityOf(core module.Core) memory.Identity {
	if core.IdentityParts.Records == nil {
		return nil
	}
	return core.IdentityParts.Records
}
