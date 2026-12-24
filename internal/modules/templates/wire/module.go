// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the templates module's composition root
// (docs/adr/0018-feature-modules.md): it builds the service on the
// shipped definitions and on what the workflows and assistant modules
// offer to check the parts, the applying on those modules' operations,
// chat's channels and labels, identity's invitations and the module's store, and returns the module's
// operations and personal data. Only the module list in internal/app
// imports it.
package wire

import (
	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/definitions"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/applying"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// Name is the module's name: its schema, fragment and kill switch.
const Name = templates.ModuleName

// Module is the templates module on its PostgreSQL store.
func Module() module.Module {
	return On(func(core module.Core) applying.Store { return postgres.NewStore(core.Pool, core.Events) })
}

// On is the module on the store newStore builds; wiretest passes the
// in-memory one.
func On(newStore func(module.Core) applying.Store) module.Module {
	return module.Module{
		Name:   Name,
		Schema: &module.Schema{Migrations: postgres.Migrations(), Rights: postgres.Rights()},
		// A template's workflow part is checked and created by workflows,
		// its assistant and skill parts by the assistant module, a data set
		// and a document by theirs.
		Needs: []string{workflows.ModuleName, assistant.ModuleName, datasets.ModuleName, documents.ModuleName},
		Configure: func(*module.Env) module.Build {
			return func(core module.Core) (module.Provides, error) { return build(core, newStore(core)) }
		},
	}
}

func build(core module.Core, store applying.Store) (module.Provides, error) {
	flows, err := module.Need[templates.Workflows](core, workflows.ModuleName)
	if err != nil {
		return module.Provides{}, err
	}
	creates, err := module.Need[applying.Workflows](core, workflows.ModuleName)
	if err != nil {
		return module.Provides{}, err
	}
	skills, err := module.Need[templates.Skills](core, assistant.ModuleName)
	if err != nil {
		return module.Provides{}, err
	}
	assistants, err := module.Need[applying.Assistants](core, assistant.ModuleName)
	if err != nil {
		return module.Provides{}, err
	}
	sets, err := module.Need[*datasets.Service](core, datasets.ModuleName)
	if err != nil {
		return module.Provides{}, err
	}
	docs, err := module.Need[*documents.Service](core, documents.ModuleName)
	if err != nil {
		return module.Provides{}, err
	}
	s, err := templates.NewService(templates.Ports{
		Owners: templates.Owners{Workflows: flows, Skills: skills, DataSets: sets, Documents: docs}, Shipped: definitions.FS,
	})
	if err != nil {
		return module.Provides{}, err
	}
	apply := applying.NewService(applying.Ports{
		Templates: s, Assistants: assistants, Channels: core.ChatParts.Channels, NewChannels: core.ChatParts.Channels, Labels: core.ChatParts.Labels,
		Invitations: core.IdentityParts.Invitations, Workflows: creates, DataSets: sets, Documents: docs, Store: store, Audit: core.Audit, Logger: core.Logger,
	})
	return module.Provides{
		API:      api.TemplatesPart{TemplatesOperations: httpapi.NewHandlers(s, apply, core.InviteResult, core.Logger)},
		Status:   httpapi.Status,
		Detail:   httpapi.Detail,
		Personal: httpapi.Personal(apply),
	}, nil
}
