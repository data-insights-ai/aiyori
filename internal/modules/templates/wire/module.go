// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the templates module's composition root
// (docs/adr/0018-feature-modules.md): it builds the service on the
// shipped definitions and on what the workflows and assistant modules
// offer to check the parts, and returns the module's operations. Only
// the module list in internal/app imports it.
package wire

import (
	"errors"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/templates"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/definitions"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// Name is the module's name: its fragment and kill switch.
const Name = templates.ModuleName

// Module is the templates module; it keeps no table until templates are
// written and applied (ADR 0039).
func Module() module.Module {
	return module.Module{
		Name: Name,
		// A template's workflow part is checked by workflows' catalog, its
		// assistant and skill parts by the assistant module.
		Needs:     []string{workflows.ModuleName, assistant.ModuleName},
		Configure: func(*module.Env) module.Build { return build },
	}
}

func build(core module.Core) (module.Provides, error) {
	flows, ok := core.Needed[workflows.ModuleName].(templates.Workflows)
	if !ok || flows == nil {
		return module.Provides{}, errors.New("the workflows module offers no check of a definition (Module.Needs)")
	}
	skills, ok := core.Needed[assistant.ModuleName].(templates.Skills)
	if !ok || skills == nil {
		return module.Provides{}, errors.New("the assistant module offers no check of a skill (Module.Needs)")
	}
	s, err := templates.NewService(templates.Ports{Workflows: flows, Skills: skills, Shipped: definitions.FS})
	if err != nil {
		return module.Provides{}, err
	}
	return module.Provides{
		API:      api.TemplatesPart{TemplatesOperations: httpapi.NewHandlers(s)},
		Status:   httpapi.Status,
		Detail:   httpapi.Detail,
		Personal: module.Personal{None: "it keeps no template a person wrote and nothing it applied yet"},
	}, nil
}
