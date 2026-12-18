// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectorstest

import (
	"time"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/internal/importing"
)

// Importer is the importer of skills the work role builds, on the runtime,
// the assistant module's skills and the fakes a test gives it; now is
// time.Now when nil.
func Importer(
	rt *connectors.Runtime, skills module.Skills, store connectors.Store, remote connectors.Remote, callers importing.Callers,
	audit connectors.Audit, now func() time.Time,
) *importing.Importer {
	return importing.New(importing.Ports{
		Runtime: rt, Scopes: skills, Skills: skills, Store: store, Remote: remote, Callers: callers, Audit: audit, Now: now,
	})
}
