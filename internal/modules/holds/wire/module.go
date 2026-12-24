// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the holds module's composition root
// (docs/adr/0018-feature-modules.md): it builds the holds service and its
// export part on their adapters and returns what the module provides to
// the core: its operations, its personal data, the export's job, and the
// Holds port in the api and in the work role, which chat asks in every
// removal and compliance in every erasure. Only the module list in
// internal/app imports it.
package wire

import (
	"context"
	"errors"
	"uuid"

	"github.com/bds421/rho-kit/data/queue/riverqueue/v2/periodic"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/holds"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/export"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/jobs"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/members"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/postgres"
)

// Name is the module's name: its schema and fragment.
const Name = holds.ModuleName

// signingSalt names the export's signing key among the secrets
// INTEGRATION_KEY derives (Core.SecretOf); the key is never stored.
var signingSalt = []byte("holds/export-signing/v1")

// StoreSet is where the module keeps its holds, their exports and the
// membership history they keep.
type StoreSet struct {
	Holds   holds.Store
	Exports export.Store
	Members members.Store
}

// Stores builds the store set; an export's job goes onto queue in the
// transaction that asks for it.
type Stores func(core module.Core, queue postgres.Queue) StoreSet

// Module is legal hold and eDiscovery export, in the module's schema.
func Module() module.Module {
	return On(func(core module.Core, queue postgres.Queue) StoreSet {
		return StoreSet{
			Holds: postgres.NewStore(core.Pool, core.Events), Exports: postgres.NewExports(core.Pool, core.Events, queue),
			Members: postgres.NewMembers(core.Pool),
		}
	})
}

// On is the module on stores; wiretest builds it on holdstest's.
func On(stores Stores) module.Module {
	return module.Module{
		Name: Name,
		// A legal hold that stops would lose what it must keep.
		AlwaysOn:  true,
		Schema:    &module.Schema{Migrations: postgres.Migrations(), Rights: postgres.Rights()},
		Configure: func(*module.Env) module.Build { return stores.build },
		Work:      func(*module.Env) module.WorkBuild { return stores.work },
		JobKinds:  func(r *periodic.Registry) { jobs.AddWorker(r, nil) },
	}
}

// build keeps the exports in the api's encrypted blob store and writes
// them there one at a time, signed with a key derived from
// INTEGRATION_KEY. Without SecretOf it fails.
func (stores Stores) build(core module.Core) (module.Provides, error) {
	if core.SecretOf == nil {
		return module.Provides{}, errors.New("holds needs SecretOf, which signs its exports")
	}
	queue := &jobs.Queue{}
	set := stores(core, queue)
	accounts := people{core.IdentityParts.Records, core.Identity}
	service := holds.NewService(holds.Ports{
		Store: set.Holds, Chats: core.ChatParts.Records, Accounts: accounts, Audit: core.Audit,
	})
	kept := members.NewService(members.Ports{Store: set.Members, Log: core.Audit, Holds: service, Chats: core.ChatParts.Records})
	exports := export.NewService(export.Ports{
		Store: set.Exports, Blobs: core.Blobs, Signer: export.NewSigner(core.SecretOf(signingSalt)),
		Source:     export.Sources{Chats: core.ChatParts.Records, Accounts: accounts, Members: kept, Modules: core.Held},
		Recipients: accounts, Audit: core.Audit,
	})
	return module.Provides{
		API:    api.HoldsPart{HoldsOperations: httpapi.NewHandlers(service, exports)},
		Status: httpapi.Status, Detail: httpapi.Detail,
		Jobs: []module.Jobs{{
			Queue: jobs.QueueName, MaxWorkers: 1, Use: queue.Use,
			Register: func(r *periodic.Registry) { jobs.AddWorker(r, exports) },
		}},
		Ports:    module.Ports{Holds: service, EncryptionPolicy: service},
		Personal: httpapi.Personal(service, exports, kept),
		Offers:   service,
	}, nil
}

// work names the holds in force in the work role, which removes messages
// too (an assistant's); it only reads them: the work role writes no event.
func (stores Stores) work(core module.Core) (module.Work, error) {
	core.Events = nil
	service := holds.NewService(holds.Ports{Store: stores(core, nil).Holds})
	return module.Work{Ports: module.Ports{Holds: service}, Offers: service}, nil
}

// people is identity as the module asks it: the accounts a hold names and
// the compliance accounts told of a change.
type people struct {
	records interface {
		AccountsOf(ctx context.Context, ids []uuid.UUID) ([]identity.User, error)
	}
	core interface {
		ComplianceIDs(ctx context.Context) ([]uuid.UUID, error)
	}
}

func (p people) AccountsOf(ctx context.Context, ids []uuid.UUID) ([]identity.User, error) {
	return p.records.AccountsOf(ctx, ids)
}

func (p people) ComplianceIDs(ctx context.Context) ([]uuid.UUID, error) {
	return p.core.ComplianceIDs(ctx)
}
