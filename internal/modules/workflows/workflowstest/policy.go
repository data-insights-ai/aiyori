// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

import (
	"context"
	"slices"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// Policy implements workflows.Store.
func (s *Store) Policy(context.Context) (workflows.Policy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.policy == nil {
		return workflows.DefaultPolicy(), nil
	}
	p := *s.policy
	p.StepKinds = slices.Clone(p.StepKinds)
	return p, nil
}

// SetPolicy implements workflows.Store.
func (s *Store) SetPolicy(_ context.Context, p workflows.Policy, from int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := 0
	if s.policy != nil {
		at = s.policy.Version
	}
	if at != from {
		return workflows.ErrConflict
	}
	p.StepKinds = slices.Clone(p.StepKinds)
	s.policy = &p
	return nil
}
