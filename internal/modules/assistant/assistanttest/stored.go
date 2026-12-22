// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistanttest

import (
	"encoding/json/v2"
	"errors"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// errNUL is what PostgreSQL says of a text or jsonb value with a NUL.
var errNUL = errors.New("assistanttest: a NUL byte no column takes")

// takes refuses the confirmation the database would: a NUL or bytes that
// are no UTF-8 in its call or its rounds.
func takes(c runs.Confirmation) error {
	raw, err := json.Marshal([]any{c.Call, c.Turns, c.Ask})
	if err != nil {
		return err
	}
	// An escaped backslash before u0000 is text about a NUL, not one.
	if strings.Contains(strings.ReplaceAll(string(raw), `\\`, ""), `\u0000`) {
		return errNUL
	}
	return nil
}
