// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package datasets

import "github.com/data-insights-ai/aiyori/internal/module"

// LiveBlock is the live block `data`: a document keeps which data set it
// shows and how, and each reader's client reads the rows, so with that
// reader's rights. It sets no Most: the blocks of one data set share a
// read, and SourceLimiter bounds what a reader's own connection is asked.
func LiveBlock() module.LiveBlock {
	column := map[string]any{"type": "string", "pattern": columnName.String()}
	return module.LiveBlock{
		Kind:      "data",
		Operation: "listDataSetRows",
		Description: "A data set of a channel (listDataSets) as a table, as one number with its trend, or as a line or bar chart. " +
			"Each reader sees the rows they may read; a data set restricted to others shows neither its name nor a row.",
		Params: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"dataSetId": map[string]any{"type": "string", "format": "uuid", "description": "The data set"},
				"as":        map[string]any{"enum": []any{"table", "number", "line", "bar"}, "description": "How it shows"},
				"columns": map[string]any{
					"type": "array", "items": column, "maxItems": MaxColumns,
					"description": "The columns it shows, by name; all that fit when absent. A number shows the first, a chart number columns only",
				},
				"axis": map[string]any{
					"type": "string", "pattern": columnName.String(),
					"description": "The text or time column along a chart's axis; when absent the first time column, and without one when the row was written",
				},
			},
			"required":             []any{"dataSetId", "as"},
			"additionalProperties": false,
		},
	}
}
