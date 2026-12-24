// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package filling_test

import (
	"reflect"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/filling"
)

// One row, or one for each object of a list; anything else is none.
func TestRowsAreTheCellsFilledWithTheRunsValues(t *testing.T) {
	values := map[string]string{"trigger.body.all": "3", "trigger.body.items": `[{"open":1},{"open":null}]`, "trigger.body.text": "x"}
	resolve := func(ref string) (string, bool, error) {
		v, ok := values[ref]
		return v, ok, nil
	}
	cells := map[string]any{"open": "{{row.open}}", "all": "{{trigger.body.all}}"}
	for name, c := range map[string]struct {
		fields map[string]any
		want   []map[string]any
		ok     bool
	}{
		"one row": {map[string]any{"cells": map[string]any{"all": "{{trigger.body.all}} of 5"}}, []map[string]any{{"all": "3 of 5"}}, true},
		"a list": {map[string]any{"rows": "{{trigger.body.items}}", "cells": cells},
			[]map[string]any{{"open": "1", "all": "3"}, {"open": "", "all": "3"}}, true},
		"no list": {map[string]any{"rows": "{{trigger.body.text}}", "cells": cells}, nil, false},
	} {
		got, ok, err := filling.Rows(c.fields, resolve)
		if err != nil || ok != c.ok || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, %v, %v", name, got, ok, err)
		}
	}
}
