// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the scim module's composition root
// (docs/adr/0018-feature-modules.md): it builds the SCIM endpoint and the
// connections' operations on identity's provisioning part and the groups
// module, which it needs. Only the module list in internal/app imports it.
package wire

import (
	"errors"
	"net/http"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/groups"
	"github.com/data-insights-ai/aiyori/internal/modules/scim"
	"github.com/data-insights-ai/aiyori/internal/modules/scim/internal/httpapi"
)

// docsPath is the handbook's page of provisioning, under PUBLIC_URL.
const docsPath = "/docs/how-to/administer/provisioning"

var errNoGroups = errors.New("scim: the module needs the groups module's service")

// Module is the SCIM endpoint and its connections; it keeps nothing.
func Module() module.Module {
	return module.Module{
		Name:      scim.ModuleName,
		Needs:     []string{groups.ModuleName},
		Configure: func(*module.Env) module.Build { return build },
	}
}

func build(core module.Core) (module.Provides, error) {
	managed, ok := core.Needed[groups.ModuleName].(*groups.Service)
	if !ok || managed == nil {
		return module.Provides{}, errNoGroups
	}
	p := core.IdentityParts.Provisioning
	base := core.PublicURL.JoinPath(httpapi.Prefix).String()
	docs := core.PublicURL.JoinPath(docsPath).String()
	endpoint := httpapi.NewEndpoint(p, managed, base, docs, core.Logger)
	return module.Provides{
		API:      api.ScimPart{ScimOperations: httpapi.NewHandlers(p, base)},
		Personal: module.Personal{None: "identity keeps the provider's id for a person with the account, the groups module the groups; the module keeps nothing"},
		Endpoint: &module.Endpoint{
			Name:  "the SCIM endpoint",
			Serve: func(module.Calls) (http.Handler, error) { return endpoint, nil },
		},
	}, nil
}
