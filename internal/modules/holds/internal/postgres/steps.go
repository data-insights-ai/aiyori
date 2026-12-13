// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/holds"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/postgres/gen"
)

// InsertStep implements holds.Store.
func (s *Store) InsertStep(ctx context.Context, st holds.Step) error { return s.insertStep(ctx, st) }

// InsertStep implements export.Store.
func (s *Exports) InsertStep(ctx context.Context, st holds.Step) error { return s.insertStep(ctx, st) }

func (b base) insertStep(ctx context.Context, st holds.Step) error {
	return b.q(ctx).InsertStep(ctx, gen.InsertStepParams{
		ID: st.ID, HoldID: maybe.Of(st.HoldID), Action: string(st.Action), ActorID: maybe.Of(st.ActorID),
		Reason: st.Reason, ExportID: maybe.Of(st.ExportID), At: st.At,
	})
}

// Steps implements holds.Store.
func (s *Store) Steps(ctx context.Context, holdID uuid.UUID) ([]holds.Step, error) {
	var rows []gen.HoldsStep
	var err error
	if holdID == (uuid.UUID{}) {
		rows, err = s.q(ctx).SettingsSteps(ctx, holds.MaxSteps)
	} else {
		rows, err = s.q(ctx).StepsOfHold(ctx, gen.StepsOfHoldParams{HoldID: &holdID, Limit: holds.MaxSteps})
	}
	if err != nil {
		return nil, err
	}
	out := make([]holds.Step, len(rows))
	for i, r := range rows {
		out[i] = holds.Step{
			ID: r.ID, HoldID: maybe.Value(r.HoldID), Action: holds.StepAction(r.Action), ActorID: maybe.Value(r.ActorID),
			Reason: r.Reason, ExportID: maybe.Value(r.ExportID), At: r.At,
		}
	}
	return out, nil
}
