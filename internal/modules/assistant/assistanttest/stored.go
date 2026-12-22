// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistanttest

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs/progress"
)

// errNUL is what PostgreSQL says of a text or jsonb value with a NUL.
var errNUL = errors.New("assistanttest: a NUL byte no column takes")

// takes refuses the confirmation the database would: a NUL or bytes that
// are no UTF-8, or more than its columns hold.
func takes(c runs.Confirmation) error {
	raw, err := json.Marshal([]any{c.Call, c.Turns, c.Ask, c.Answer})
	if err != nil {
		return err
	}
	// An escaped backslash before u0000 is text about a NUL, not one.
	if strings.Contains(strings.ReplaceAll(string(raw), `\\`, ""), `\u0000`) {
		return errNUL
	}
	if n := max(progress.StoredBytes(c.Call), progress.StoredBytes(c.Ask)); n > progress.MaxStoredCall {
		return fmt.Errorf("assistanttest: a call of %d bytes", n)
	}
	if n := progress.StoredBytes(c.Turns); n > progress.MaxStoredTurns {
		return fmt.Errorf("assistanttest: rounds of %d bytes", n)
	}
	return nil
}
