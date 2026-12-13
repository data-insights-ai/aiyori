// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package availability

import (
	"context"
	"time"

	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Store is what finds whose do not disturb turns, beside notify.Store;
// internal/notify/postgres implements it.
type Store interface {
	notify.Store

	// SettingsChangingBetween returns the settings of everyone whose do
	// not disturb may have turned on or off in (since, until]: those with
	// notification hours, and those whose own pause ran out then.
	SettingsChangingBetween(ctx context.Context, since, until time.Time) ([]notify.Settings, error)
}
