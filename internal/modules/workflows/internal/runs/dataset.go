// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"slices"
	"strconv"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
)

// DataSets are what the dataset steps fill; the datasets module answers
// it.
type DataSets interface {
	// Fill writes a step's rows as the workflow's owner in ctx, or keeps
	// them until a person accepts them (Filled.Waits).
	Fill(ctx context.Context, in datasets.Fill) (datasets.Filled, error)
	// Withdraw takes back a first write that waits under a step's effect
	// id, whose run ended without it.
	Withdraw(ctx context.Context, effectID uuid.UUID) error
	// RunFailed keeps on the data sets a workflow fills that its run,
	// begun at began, failed before it wrote; one written since is left.
	RunFailed(ctx context.Context, workflowID uuid.UUID, began time.Time) error
	// ReadsRun reports whether the caller may read what a workflow's run
	// that began at began wrote into the data sets ids.
	ReadsRun(ctx context.Context, workflowID uuid.UUID, ids []uuid.UUID, began time.Time) (bool, error)
}

// decisionRecheck is how long a first write that waits for a person looks
// again by itself, should the wake of their decision be lost.
const decisionRecheck = time.Hour

// dataSet writes the step's rows into its data set, with the rights of
// the workflow's owner now. The step's effect id is the first row's, so a
// job that runs twice writes once.
func (s *Service) dataSet(ctx context.Context, a act) (outcome, error) {
	if s.p.DataSets == nil {
		return outcome{failed: workflows.ErrorUnavailable}, nil
	}
	id, err := targetOf(a, "dataSet")
	if err != nil {
		return outcome{failed: workflows.ErrorStepFailed}, nil //nolint:nilerr // a data set the engine cannot read fails the step
	}
	rows, ok, err := s.rowsOf(a)
	if err != nil {
		return outcome{}, err
	}
	if !ok {
		return outcome{failed: workflows.ErrorStepFailed}, nil
	}
	written := func(n int) outcome {
		return outcome{
			values: map[string]string{"steps." + a.step.ID + ".rows": strconv.Itoa(n)},
			acted:  acted(a, a.r.ChannelID, map[string]string{"dataSetId": id.String(), "rows": strconv.Itoa(n)}),
		}
	}
	if len(rows) == 0 {
		return written(0), nil
	}
	out, err := s.p.DataSets.Fill(a.owner, datasets.Fill{
		DataSetID: id, WorkflowID: a.w.ID, EffectID: a.claim.EffectID, Rows: rows, Propose: a.w.Autonomy == identity.AutonomyPropose,
	})
	switch {
	case refused(err) || refusedFill(err):
		return outcome{failed: workflows.ErrorStepFailed}, nil
	case err != nil:
		return outcome{}, err
	case out.Waits:
		return outcome{waitUntil: a.now.Add(decisionRecheck)}, nil
	}
	return written(out.Rows), nil
}

// refusedFill reports whether the data set refused the write for good; a
// change of its settings meanwhile (ErrStale) may pass.
func refusedFill(err error) bool {
	return slices.ContainsFunc([]error{
		datasets.ErrNotFound, datasets.ErrForbidden, datasets.ErrInvalidInput, datasets.ErrConflict, datasets.ErrTooMany,
		datasets.ErrDetached, datasets.ErrRejected,
	}, func(e error) bool { return errors.Is(err, e) })
}

// rowsOf are the step's rows, filled with the run's values as they are:
// one, or one for each object of the list its rows name. False when that
// is no list of objects.
func (s *Service) rowsOf(a act) ([]map[string]any, bool, error) {
	cells, _ := a.step.Fields["cells"].(map[string]any)
	resolve := s.resolver(a)
	from, listed := a.step.Fields["rows"].(string)
	if !listed {
		row, err := filled(cells, resolve)
		return []map[string]any{row}, true, err
	}
	ref, _ := definition.WholeReference(from)
	text, _, err := resolve(ref)
	if err != nil {
		return nil, false, err
	}
	var items []map[string]jsontext.Value
	if json.Unmarshal([]byte(text), &items) != nil {
		return nil, false, nil
	}
	out := make([]map[string]any, len(items))
	for i, item := range items {
		out[i], err = filled(cells, func(ref string) (string, bool, error) {
			if field, ofRow := definition.RowField(ref); ofRow {
				v, has := item[field]
				return textOf(v), has, nil
			}
			return resolve(ref)
		})
		if err != nil {
			return nil, false, err
		}
	}
	return out, true, nil
}

func filled(cells map[string]any, resolve engine.Resolve) (map[string]any, error) {
	out := make(map[string]any, len(cells))
	for name, v := range cells {
		text, _ := v.(string)
		cell, err := engine.Fill(text, resolve)
		if err != nil {
			return nil, err
		}
		out[name] = cell
	}
	return out, nil
}

// textOf is a JSON value as a cell's text: a string as it is, nothing for
// null, any other as JSON.
func textOf(v jsontext.Value) string {
	var s string
	if v.Kind() == 'n' || json.Unmarshal(v, &s) == nil {
		return s
	}
	return string(v)
}

// sourceFailed keeps a failed run on the data sets the workflow fills, so
// their readers learn why nothing new came. The run has ended: an error
// here is only logged.
func (s *Service) sourceFailed(ctx context.Context, w workflows.Workflow, r workflows.Run) {
	if s.p.DataSets == nil {
		return
	}
	if err := s.p.DataSets.RunFailed(ctx, w.ID, r.CreatedAt); err != nil {
		s.p.Logger.ErrorContext(ctx, "a failed run is not on its data sets", "workflowId", w.ID, "error", err)
	}
}

// hide leaves the runs' data out for who does not manage the workflow,
// and for a manager who may not read what a run wrote into a data set.
func (s *Service) hide(ctx context.Context, rs []Detail, manages bool) error {
	filled := map[int][]uuid.UUID{}
	for i, r := range rs {
		shown := manages
		if manages && s.p.DataSets != nil {
			ids, known := filled[r.Version]
			if !known {
				def, err := s.p.Store.VersionOf(ctx, r.WorkflowID, r.Version)
				if err != nil && !errors.Is(err, workflows.ErrNotFound) {
					return err
				}
				if err == nil {
					for _, d := range definition.Check(def).DataSets {
						ids = append(ids, d.ID)
					}
				}
				filled[r.Version] = ids
			}
			var err error
			if shown, err = s.p.DataSets.ReadsRun(ctx, r.WorkflowID, ids, r.CreatedAt); err != nil {
				return err
			}
		}
		if !shown {
			rs[i].Data = nil
		}
	}
	return nil
}
