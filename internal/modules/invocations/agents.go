// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/runtime"
)

// Described is an agent as an invocation needs it: its runtime, its
// owner (Nobody for the organization's) and the host an external one's
// webhook sends to.
type Described = runtime.Described

// Describe derives the runtime of the agent id of kind
// (runtime.Describer.Describe).
func (s *Service) Describe(ctx context.Context, id uuid.UUID, kind identity.Kind) (Described, error) {
	return s.describer.Describe(ctx, id, kind)
}

// ServiceRuntimes implements identity.Runtimes: the runtime of each
// service account of ids, as Describe derives it, for identity to show.
func (s *Service) ServiceRuntimes(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Runtime, error) {
	return s.describer.ServiceRuntimes(ctx, ids)
}
