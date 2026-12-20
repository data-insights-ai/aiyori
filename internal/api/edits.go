// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package api

import (
	"encoding/json/v2"
	"fmt"

	"github.com/getkin/kin-openapi/openapi3"
)

// DecodeAs reads raw, a JSON object an operation takes as free-form (the
// edits of acceptProposal, whose kind's module owns their shape), as the
// contract's schema of that name and then as T, so it is checked as
// strictly as a request body: a value the schema refuses is invalid,
// wrapped, with what is wrong. Nil raw is T's zero value.
func DecodeAs[T any](schema string, raw []byte, invalid error) (T, error) {
	var out T
	if raw == nil {
		return out, nil
	}
	spec, err := GetSpec()
	if err != nil {
		return out, err
	}
	ref := spec.Components.Schemas[schema]
	if ref == nil || ref.Value == nil {
		return out, fmt.Errorf("api: the contract has no schema %s", schema)
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return out, fmt.Errorf("%w: edits: %w", invalid, err)
	}
	if err := ref.Value.VisitJSON(value, openapi3.MultiErrors()); err != nil {
		return out, fmt.Errorf("%w: edits: %w", invalid, err)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, fmt.Errorf("%w: edits: %w", invalid, err)
	}
	return out, nil
}
