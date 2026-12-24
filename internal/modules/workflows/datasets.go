// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
)

// The data sets a workflow's dataset steps fill
// (docs/explanation/data-sets.md): checked as the writer, connected with
// its save.

// checkDataSets checks as the caller that the steps may fill what they
// name.
func (s *Service) checkDataSets(ctx context.Context, c definition.Checked) ([]Problem, error) {
	var out []Problem
	for _, d := range c.DataSets {
		if s.p.DataSets == nil {
			out = append(out, problem("/definition"+d.Path+"/dataSet", definition.CodeDataSet, nil))
			continue
		}
		err := s.p.DataSets.CheckFill(ctx, d.ID, d.Columns)
		switch {
		case err == nil:
		case errors.Is(err, datasets.ErrInvalidInput):
			out = append(out, problem("/definition"+d.Path+"/cells", definition.CodeDataSetCells, nil))
		case refusedFill(err):
			out = append(out, problem("/definition"+d.Path+"/dataSet", definition.CodeDataSet, nil))
		default:
			return nil, err
		}
	}
	return out, nil
}

func refusedFill(err error) bool {
	return errors.Is(err, datasets.ErrNotFound) || errors.Is(err, datasets.ErrForbidden) || errors.Is(err, datasets.ErrConflict) ||
		chat.Unreadable(err) || errors.Is(err, chat.ErrForbidden) || errors.Is(err, chat.ErrArchived) || errors.Is(err, chat.ErrConflict) ||
		identity.Refused(err)
}

// unowned refuses a data set in a workspace workflow: each row keeps whose
// rights wrote it, and that workflow has no owner.
func unowned(scope Scope, c definition.Checked) []Problem {
	if scope != ScopeWorkspace {
		return nil
	}
	var out []Problem
	for _, d := range c.DataSets {
		out = append(out, problem("/definition"+d.Path+"/dataSet", definition.CodeDataSet, nil))
	}
	return out
}

// connected runs save, the caller's save of a workflow, and makes it fill
// what its definition names, where it did or does name any: both or
// neither, so no workflow is left that fills nothing.
func (s *Service) connected(ctx context.Context, id uuid.UUID, before, now []byte, save func(ctx context.Context) error) error {
	ids := dataSetsOf(now)
	if s.p.DataSets == nil || len(ids) == 0 && len(dataSetsOf(before)) == 0 {
		return save(ctx)
	}
	return s.p.Store.InTx(ctx, func(ctx context.Context) error {
		if err := save(ctx); err != nil {
			return err
		}
		return s.p.DataSets.Connect(ctx, id, ids)
	})
}

func dataSetsOf(def []byte) []uuid.UUID {
	if len(def) == 0 {
		return nil
	}
	var out []uuid.UUID
	for _, d := range definition.Check(def).DataSets {
		out = append(out, d.ID)
	}
	return out
}
