// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package hooks

import (
	"context"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Use counts a call the trust rule t lets run against its caps, as the
// api runs it (moduletools); false when the hour's caps are reached.
func (s *Service) Use(ctx context.Context, t *runs.Trusted) (bool, error) {
	ok, _, err := s.store.UseWithin(ctx, t.Hook, s.now(), t.External, runs.Caps{Calls: t.CallsPerHour, External: t.ExternalPerHour})
	return ok && err == nil, err
}

// UseRule counts a call of the work role's own tools (web, browser,
// sandbox, connectors) that the trust rule id lets run, with external
// outside recipients, against the caps the api reads for the rule; the
// work role writes no count. A rule that is no active trust rule of the
// chain rs binds counts nothing: assistant.ErrNotFound, so a run spends
// only its own rules' budgets.
func (s *Service) UseRule(ctx context.Context, rs runs.RunScope, id uuid.UUID, external int) (bool, runs.Caps, error) {
	bound, err := s.store.Bound(ctx, rs)
	if err != nil {
		return false, runs.Caps{}, err
	}
	i := slices.IndexFunc(bound, func(h Hook) bool { return h.ID == id })
	if i < 0 {
		return false, runs.Caps{}, assistant.ErrNotFound
	}
	h := bound[i]
	if h.Action != ActionTrust || h.Mode != ModeActive {
		return false, runs.Caps{}, assistant.ErrNotFound
	}
	p, err := s.store.Policy(ctx)
	if err != nil {
		return false, runs.Caps{}, err
	}
	caps := runs.Caps{Calls: perHour(h, h.Trust.CallsPerHour, p.CallsPerHour), External: perHour(h, h.Trust.ExternalPerHour, p.ExternalPerHour)}
	return s.store.UseWithin(ctx, id, s.now(), max(external, 0), caps)
}
