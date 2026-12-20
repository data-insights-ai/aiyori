// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

import (
	"encoding/json/v2"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// actedInHeld reports whether r is a run of a person's own workflow that
// acted in a held channel, as ExpireRunData keeps it: one its version
// names as a place, or one its data holds. The caller holds s.mu.
func (s *Store) actedInHeld(r workflows.Run, held []uuid.UUID) bool {
	if r.PersonID == (uuid.UUID{}) {
		return false
	}
	named := func(v string) bool {
		return slices.ContainsFunc(held, func(c uuid.UUID) bool { return c.String() == v })
	}
	for _, v := range r.Data {
		if named(v) {
			return true
		}
	}
	for _, v := range s.versions[r.WorkflowID] {
		if v.Number != r.Version {
			continue
		}
		var def any
		if json.Unmarshal(v.Definition, &def) == nil && slices.ContainsFunc(placesIn(def), named) {
			return true
		}
	}
	return false
}

// placesIn are the values of every "place" field anywhere in a decoded
// definition.
func placesIn(v any) []string {
	var out []string
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			if p, ok := x.(string); ok && k == "place" {
				out = append(out, p)
			}
			out = append(out, placesIn(x)...)
		}
	case []any:
		for _, x := range t {
			out = append(out, placesIn(x)...)
		}
	}
	return out
}
