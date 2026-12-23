// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package engine

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
)

// Replaced are the steps that turn d into to, a single one whatever their
// size; nil when both read the same.
func (d Doc) Replaced(to Doc) (jsontext.Value, error) {
	now, err := d.JSON()
	if err != nil {
		return nil, fmt.Errorf("documents/engine: write the document: %w", err)
	}
	then, err := to.JSON()
	if err != nil {
		return nil, fmt.Errorf("documents/engine: write the document: %w", err)
	}
	if bytes.Equal(now, then) {
		return nil, nil
	}
	var tree struct {
		Content jsontext.Value `json:"content"`
	}
	if err := json.Unmarshal(then, &tree); err != nil {
		return nil, fmt.Errorf("documents/engine: read the document: %w", err)
	}
	type slice struct {
		Content jsontext.Value `json:"content"`
	}
	return json.Marshal([]any{struct {
		StepType string `json:"stepType"`
		From     int    `json:"from"`
		To       int    `json:"to"`
		Slice    slice  `json:"slice"`
	}{"replace", 0, d.node.Content().Size(), slice{tree.Content}}})
}
