// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"errors"
)

// Interrupted says a job that ended with err was cut off by a stop of the
// work role, wherever in it the stop came: no attempt of it failed, and it
// goes back for the next client at once.
func Interrupted(ctx context.Context, err error) bool {
	return errors.Is(err, ErrInterrupted) || err != nil && errors.Is(ctx.Err(), context.Canceled)
}
