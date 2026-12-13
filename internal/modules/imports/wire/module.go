// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the imports module's composition root
// (docs/adr/0018-feature-modules.md): it reads the module's settings,
// builds the service on its adapters and returns what the module provides
// to the core. Only the module list in internal/app imports it.
package wire

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/bds421/rho-kit/data/queue/riverqueue/v2/periodic"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji"
	"github.com/data-insights-ai/aiyori/internal/modules/imports"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/jobs"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/people"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/steps"
)

// Name is the module's name: its schema, fragment and settings' prefix.
const Name = "imports"

// Module is the imports from Mattermost, in the module's schema.
func Module() module.Module {
	return On(func(core module.Core, queue postgres.Queue) StoreSet {
		store := postgres.NewStore(core.Pool, core.Events, queue)
		return StoreSet{Imports: store, People: store.People()}
	})
}

// StoreSet is where the module keeps its runs and the people of an
// archive.
type StoreSet struct {
	Imports imports.Store
	People  people.Store
}

// Stores builds the store set; a run's next step goes onto queue in the
// transaction that asks for it, and its events go through core.Events.
type Stores func(core module.Core, queue postgres.Queue) StoreSet

// On is the imports module on stores; wiretest builds it on importstest's.
// It needs the emoji module, which adds an archive's custom emoji.
func On(stores Stores) module.Module {
	return module.Module{
		Name:   Name,
		Needs:  []string{emoji.ModuleName},
		Schema: &module.Schema{Migrations: postgres.Migrations(), Rights: postgres.Rights()},
		Configure: func(env *module.Env) module.Build {
			s := Settings(env)
			return func(core module.Core) (module.Provides, error) { return stores.build(core, s) }
		},
		Work: func(*module.Env) module.WorkBuild { return stores.work },
		Commands: []module.Command{{
			Name: "import-archive", API: true, Run: importArchive,
			Usage: "store a Mattermost bulk export that lies on the host as a new import, as the operator: import-archive /import/export.zip",
		}},
	}
}

// Settings reads the bounds of an import's archive
// (docs/reference/configuration.md, IMPORT_*).
func Settings(env *module.Env) imports.Settings {
	s := imports.DefaultSettings
	mb := env.PositiveInt("IMPORT_MAX_ARCHIVE_MB", int(s.MaxArchiveSize>>20))
	if mb > imports.MaxArchiveSize>>20 {
		env.Fail(fmt.Errorf("IMPORT_MAX_ARCHIVE_MB must be at most %d", imports.MaxArchiveSize>>20))
	}
	s.MaxArchiveSize = int64(min(mb, imports.MaxArchiveSize>>20)) << 20
	s.MaxEntries = env.PositiveInt("IMPORT_MAX_ENTRIES", s.MaxEntries)
	s.MaxLines = env.PositiveInt("IMPORT_MAX_LINES", s.MaxLines)
	s.ArchiveDays = env.PositiveInt("IMPORT_ARCHIVE_DAYS", s.ArchiveDays)
	return s
}

// build writes through identity, chat, the emoji module and audit, keeps
// the archive in the api's encrypted blob store, which only the api may
// open, and works its steps there one at a time. Without the emoji
// module's service it fails.
func (stores Stores) build(core module.Core, s imports.Settings) (module.Provides, error) {
	custom, ok := core.Needed[emoji.ModuleName].(*emoji.Service)
	if !ok || custom == nil {
		return module.Provides{}, errNoEmoji
	}
	queue := &jobs.Queue{}
	set := stores(core, queue)
	mapping := people.New(set.People, core.Accounts(), core.Audit)
	ports := imports.Ports{
		Store: set.Imports, Blobs: core.Blobs, Mapping: mapping,
		People: core.Accounts(), Chats: core.ChatParts.Importing, Emoji: custom, Audit: core.Audit, Detect: http.DetectContentType,
		Own: own{people: core.IdentityParts.People, pictures: core.IdentityParts.Pictures, notify: core.NotifyParts.Preferences, presence: core.ChatParts.Presence},
	}
	service := imports.NewService(ports, s)
	return module.Provides{
		API:    api.ImportsPart{ImportsOperations: httpapi.NewHandlers(service, mapping)},
		Status: httpapi.Status, Detail: httpapi.Detail,
		Jobs: []module.Jobs{{
			Queue: jobs.QueueName, MaxWorkers: 1, Use: queue.Use,
			Register: func(r *periodic.Registry) { jobs.AddWorker(r, steps.New(service, ports, s)) },
		}},
		Personal: httpapi.Personal(service),
		Hears:    hears(service),
	}, nil
}

// hears forgets what imports gave a message deleted here.
func hears(s *imports.Service) map[module.CoreEvent]module.Hear {
	return map[module.CoreEvent]module.Hear{
		module.CoreEvent(chat.MessageDeleted): func(ctx context.Context, payload []byte) error {
			ids, err := module.ParseEventIDs(payload)
			if err != nil {
				return err
			}
			return s.ForgetMessage(ctx, ids.MessageID)
		},
	}
}

// errNoEmoji is a build without the emoji module's service.
var errNoEmoji = errors.New("imports needs the emoji module's service")

// work is the module in the work role: the daily walk that forgets what
// imports gave messages that are gone (jobs.AddForgetGone), on the work
// role's registry, whose client leads and so runs periodic tasks.
func (stores Stores) work(core module.Core) (module.Work, error) {
	service := imports.NewService(imports.Ports{Store: stores(core, &jobs.Queue{}).Imports, Chats: core.ChatParts.Importing}, imports.DefaultSettings)
	return module.Work{
		Register: func(r *periodic.Registry) { jobs.AddForgetGone(r, service) },
		// Forgetting what is gone is personal data going at its time.
		Cleanups: []string{jobs.ForgetGoneName},
		Use:      func(*river.Client[pgx.Tx]) {}, // it inserts no job
	}, nil
}
