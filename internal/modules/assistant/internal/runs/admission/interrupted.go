// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package admission

import (
	"context"
	"errors"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Interrupted says a job that ended with err was cut off by a stop of the
// work role, wherever in it the stop came: no attempt of it failed, and it
// goes back for the next client at once.
func Interrupted(ctx context.Context, err error) bool {
	return errors.Is(err, runs.ErrInterrupted) || err != nil && errors.Is(ctx.Err(), context.Canceled)
}
