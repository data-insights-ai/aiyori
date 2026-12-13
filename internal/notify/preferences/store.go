// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package preferences

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Store is what saves a person's settings and overrides, beside notify.Store;
// internal/notify/postgres implements it.
type Store interface {
	notify.Store

	SaveSettings(ctx context.Context, s notify.Settings, at time.Time) error
	// LockSettings returns a person's settings, the defaults before their
	// first change, and holds them against other changes until the
	// transaction ends; only inside InTx.
	LockSettings(ctx context.Context, userID uuid.UUID, at time.Time) (notify.Settings, error)
	// SaveChannelSettings stores an override; one that differs in nothing
	// is removed.
	SaveChannelSettings(ctx context.Context, userID uuid.UUID, c notify.ChannelSettings) error
}
