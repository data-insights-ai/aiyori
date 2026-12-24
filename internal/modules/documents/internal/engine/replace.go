// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package engine

import (
	"encoding/json/jsontext"
	"fmt"

	prosemirror "github.com/zweiundeins/prosemirror-go"
)

// Replaced are the steps that turn d into to, a single one whatever its
// size, over the range where they differ alone, so what stands outside it
// keeps its place; nil when both read the same.
func (d Doc) Replaced(to Doc) (jsontext.Value, error) {
	step := prosemirror.RestoreStep(d.node, to.node)
	if step == nil {
		return nil, nil
	}
	out, err := prosemirror.MarshalSteps([]prosemirror.Step{step})
	if err != nil {
		return nil, fmt.Errorf("documents/engine: write the steps: %w", err)
	}
	return out, nil
}
