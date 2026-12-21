// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package limits

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/refusals"
)

// Busiest is how many of the most used are shown of each cap.
const Busiest = 10

// Used is how many counted invocations one asker or conversation had.
type Used struct {
	ID   uuid.UUID
	Used int
}

// UseStore counts the logged invocations the caps count. The limiters
// keep no count anyone can read, so the log is the use's record.
type UseStore interface {
	// Busiest are the askers and the conversations with the most
	// invocations since, of a trigger not in uncapped, most first, at
	// most n of each.
	Busiest(ctx context.Context, uncapped []string, since time.Time, n int) (askers, channels []Used, err error)
}

// Use is the caps with what the busiest askers and conversations used of
// them in the hour before now.
type Use struct {
	Sizes
	Askers, Channels []Used
}

// UseOf is the caps' use, for an admin.
func UseOf(ctx context.Context, st UseStore, sizes Sizes, now time.Time) (Use, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Use{}, err
	}
	if !p.ActsAsAdmin() {
		return Use{}, refusals.ErrForbidden
	}
	askers, channels, err := st.Busiest(ctx, uncapped, now.Add(-time.Hour), Busiest)
	if err != nil {
		return Use{}, err
	}
	return Use{Sizes: sizes, Askers: askers, Channels: channels}, nil
}
