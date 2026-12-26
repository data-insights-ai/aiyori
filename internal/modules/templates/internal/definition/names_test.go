// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/templates/internal/definition"
)

// A part is known by the first of its name in the template, its own name
// and its place.
func TestAPartIsKnownByItsName(t *testing.T) {
	for want, part := range map[string]map[string]any{
		"as:figures":                   {"kind": "dataset", "as": "figures", "name": "Figures"},
		"name:Greet":                   {"kind": "workflow", "name": "Greet", "channelId": "{{params.channel}}"},
		"title:Guide":                  {"kind": "document", "title": "Guide"},
		"section:purpose":              {"kind": "document", "section": "purpose"},
		"channelId:{{params.channel}}": {"kind": "membership", "channelId": "{{params.channel}}"},
		"":                             {"kind": "agent", "displayName": "Kit"},
	} {
		if got := definition.KeyOf(part); got != want {
			t.Errorf("%v: %q, want %q", part, got, want)
		}
	}
}

// A value holds while the parameter accepts it.
func TestAValueHoldsWhileItsParameterAcceptsIt(t *testing.T) {
	p := definition.Parameter{Name: "tone", Type: "text", MaxLength: 5}
	for v, want := range map[any]bool{"calm": true, "very calm": false, 3.0: false} {
		if got := definition.Holds(p, v); got != want {
			t.Errorf("%v: %v", v, got)
		}
	}
}
