// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocationstest

import (
	"context"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// AccessChanged implements invocations.Store: in a transaction only, and
// kept only when it commits.
func (s *Store) AccessChanged(_ context.Context, channel uuid.UUID) error {
	if !s.m.InTx() {
		return moduletest.ErrOutsideTx
	}
	defer s.lock()()
	s.data().changed = append(s.data().changed, channel)
	return nil
}

// SettingsChanged implements invocations.Store, as AccessChanged for the
// workspace: Changed lists it as the nil id.
func (s *Store) SettingsChanged(ctx context.Context) error {
	return s.AccessChanged(ctx, uuid.UUID{})
}

// RuntimeChanged implements invocations.Store: in a transaction only,
// and kept only when it commits (RuntimesChanged).
func (s *Store) RuntimeChanged(_ context.Context, agent uuid.UUID) error {
	if !s.m.InTx() {
		return moduletest.ErrOutsideTx
	}
	defer s.lock()()
	s.data().runtimes = append(s.data().runtimes, agent)
	return nil
}

// telling writes the events in a transaction, and refuses them outside
// one, where they would go out without their change.
func telling(t *testing.T, s invocations.Store) {
	ctx := t.Context()
	if s.AccessChanged(ctx, uuid.NewV7()) == nil || s.SettingsChanged(ctx) == nil || s.RuntimeChanged(ctx, uuid.NewV7()) == nil {
		t.Error("an event outside a transaction")
	}
	err := s.InTx(ctx, func(ctx context.Context, tx invocations.Store) error {
		if err := tx.AccessChanged(ctx, uuid.NewV7()); err != nil {
			return err
		}
		if err := tx.RuntimeChanged(ctx, uuid.NewV7()); err != nil {
			return err
		}
		return tx.SettingsChanged(ctx)
	})
	must(t, err)
}

// RuntimesChanged are the agents whose agent_runtime.changed committed,
// in order.
func (s *Store) RuntimesChanged() []uuid.UUID {
	defer s.lock()()
	return slices.Clone(s.data().runtimes)
}

// Changed are the conversations whose agent_access.changed committed, in
// order, the nil id for each agent_settings.changed.
func (s *Store) Changed() []uuid.UUID {
	defer s.lock()()
	return slices.Clone(s.data().changed)
}
