// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

import (
	"maps"
	"slices"
	"strings"
	"uuid"
)

// maxColumns is the most columns a data set has (datasets.MaxColumns).
const maxColumns = 20

// DataSet is a data set a step fills, with the columns it names.
type DataSet struct {
	ID      uuid.UUID
	Path    string
	Columns []string
}

// rowPrefix is how a cell names a field of the row it is filled from.
const rowPrefix = "row."

// rowScope is sc with the fields of a dataset step's row.
func rowScope(sc scope) scope {
	return scope{outer: &sc, values: map[string]ValueType{rowPrefix + "*": ValueText}}
}

// dataSet is a data set's id, written in the definition: data never
// chooses who reads it (docs/explanation/workflows.md, "Data fills text,
// never targets"). A template has an example there, as for a place.
func (c *checker) dataSet(path string, v any) {
	if m, isObject := v.(map[string]any); isObject {
		c.example(path, FieldDataSet, m)
		return
	}
	s, _ := v.(string)
	if _, err := uuid.Parse(s); err != nil {
		c.add(path, CodeTargetID, Params{"type": string(FieldDataSet)})
	}
}

// checkDataSet records the data set with its columns, and lets cells name
// a row's fields only where there are rows.
func checkDataSet(n node, c *checker) {
	cells, _ := n.fields["cells"].(map[string]any)
	rows, listed := n.fields["rows"].(string)
	if _, whole := wholeReference(rows); listed && !whole {
		c.add(n.path+"/rows", CodeReference, nil)
	}
	if !listed && slices.ContainsFunc(slices.Collect(maps.Values(cells)), namesRow) {
		c.add(n.path+"/rows", CodeNeeded, nil)
	}
	s, _ := n.fields["dataSet"].(string)
	if id, err := uuid.Parse(s); err == nil {
		c.out.DataSets = append(c.out.DataSets, DataSet{ID: id, Path: n.path, Columns: slices.Sorted(maps.Keys(cells))})
	}
}

func namesRow(cell any) bool {
	s, _ := cell.(string)
	return slices.ContainsFunc(References(s), func(ref string) bool { return strings.HasPrefix(ref, rowPrefix) })
}

// RowField is the field of a dataset step's row that ref names.
func RowField(ref string) (string, bool) { return strings.CutPrefix(ref, rowPrefix) }

// WholeReference is the value s names when it is one {{reference}}.
func WholeReference(s string) (string, bool) { return wholeReference(s) }
