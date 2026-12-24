// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition_test

import (
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
)

func TestTextsAreEveryStringWithItsPointer(t *testing.T) {
	got := definition.TextsOf([]byte(`{"steps":[{"id":"a","headers":{"x/y":"v"}}]}`))
	want := []definition.Text{
		{Path: "/steps", Text: "steps"},
		{Path: "/steps/0/headers", Text: "headers"},
		{Path: "/steps/0/headers/x~1y", Text: "x/y"},
		{Path: "/steps/0/headers/x~1y", Text: "v"},
		{Path: "/steps/0/id", Text: "id"},
		{Path: "/steps/0/id", Text: "a"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v", got)
	}
	if got := definition.TextsOf([]byte(`{`)); got != nil {
		t.Errorf("of no JSON: %+v", got)
	}
}
