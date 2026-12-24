// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition_test

import (
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
)

// A dataset step names its data set by id alone, and its cells a row's
// fields only where it goes through rows.
func TestADatasetStep(t *testing.T) {
	const id = "0199f2a0-0000-7000-8000-000000000001"
	step := func(fields string) definition.Checked {
		return definition.Check([]byte(`{"trigger":{"kind":"webhook"},"steps":[{"id":"fill","kind":"dataset",` + fields + `}]}`))
	}
	for name, c := range map[string]struct {
		fields string
		want   definition.Code
	}{
		"one row":          {`"dataSet":"` + id + `","cells":{"open":"{{trigger.body.open}}"}`, ""},
		"a list of rows":   {`"dataSet":"` + id + `","rows":"{{trigger.body.items}}","cells":{"open":"{{row.open}}"}`, ""},
		"a row without":    {`"dataSet":"` + id + `","cells":{"open":"{{row.open}}"}`, definition.CodeNeeded},
		"rows as text":     {`"dataSet":"` + id + `","rows":"all","cells":{"open":"1"}`, definition.CodeReference},
		"a chosen target":  {`"dataSet":"{{trigger.body.set}}","cells":{"open":"1"}`, definition.CodeTargetID},
		"no cells":         {`"dataSet":"` + id + `"`, definition.CodeNeeded},
		"an unknown value": {`"dataSet":"` + id + `","cells":{"open":"{{trigger.text}}"}`, definition.CodeUnknownReference},
	} {
		got := step(c.fields)
		if c.want == "" {
			if len(got.Problems) != 0 || len(got.DataSets) != 1 || got.DataSets[0].ID.String() != id || !slices.Equal(got.DataSets[0].Columns, []string{"open"}) {
				t.Errorf("%s: %+v", name, got)
			}
			continue
		}
		if len(got.Problems) != 1 || got.Problems[0].Code != c.want {
			t.Errorf("%s: %+v, want %s", name, got.Problems, c.want)
		}
	}
}
