// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package filling makes the rows a `dataset` step writes into its data set
// from the step's cells and the run's values (docs/explanation/workflows.md,
// "Steps").
package filling

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"slices"

	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
)

// Rows are the rows a dataset step's fields say, filled with the run's
// values as they are: one, or one for each object of the list they name.
// False when that is no list of objects.
func Rows(fields map[string]any, resolve engine.Resolve) ([]map[string]any, bool, error) {
	cells, _ := fields["cells"].(map[string]any)
	from, listed := fields["rows"].(string)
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

// Refused reports whether the data set refused the write for good; a
// change of its settings meanwhile (ErrStale) may pass.
func Refused(err error) bool {
	return slices.ContainsFunc([]error{
		datasets.ErrNotFound, datasets.ErrForbidden, datasets.ErrInvalidInput, datasets.ErrConflict, datasets.ErrTooMany,
		datasets.ErrDetached, datasets.ErrRejected,
	}, func(e error) bool { return errors.Is(err, e) })
}
