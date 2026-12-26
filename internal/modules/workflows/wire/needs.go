// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"errors"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
)

// needs are the services of the modules it needs.
type needs struct {
	reminders *reminders.Service
	record    *memory.Service
	calls     *integrations.Service
	documents *documents.Service
	dataSets  *datasets.Service
	tools     *connectors.Service
	agents    *invocations.Service
}

func needsOf(core module.Core) (needs, error) {
	var n needs
	var errs [7]error
	n.reminders, errs[0] = module.Need[*reminders.Service](core, reminders.ModuleName)
	n.record, errs[1] = module.Need[*memory.Service](core, memory.ModuleName)
	n.calls, errs[2] = module.Need[*integrations.Service](core, integrations.ModuleName)
	n.documents, errs[3] = module.Need[*documents.Service](core, documents.ModuleName)
	n.dataSets, errs[4] = module.Need[*datasets.Service](core, datasets.ModuleName)
	n.tools, errs[5] = module.Need[*connectors.Service](core, connectors.ModuleName)
	n.agents, errs[6] = module.Need[*invocations.Service](core, invocations.ModuleName)
	return n, errors.Join(errs[:]...)
}
