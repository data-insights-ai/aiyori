// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package availability

import (
	"context"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Availability is whether a person does not want to be disturbed now.
// When that changes is the person's own (their Preferences): others learn
// only the yes or no, not their hours or how long they are away.
type Availability struct {
	UserID       uuid.UUID
	DoNotDisturb bool
}

// Availability answers for up to 100 people; anyone signed in may ask.
// A guest learns nobody's, as presence shows a guest none (docs/explanation/guests.md):
// every answer to a guest is no.
func (s *Service) Availability(ctx context.Context, ids []uuid.UUID) ([]Availability, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 || len(ids) > maxAvailability {
		return nil, fmt.Errorf("%w: userIds: 1 to %d", notify.ErrInvalidInput, maxAvailability)
	}
	var away []uuid.UUID
	if !p.Guest() {
		away, err = s.DoNotDisturb(ctx, ids)
	}
	if err != nil {
		return nil, err
	}
	out := make([]Availability, len(ids))
	for i, id := range ids {
		out[i] = Availability{UserID: id, DoNotDisturb: slices.Contains(away, id)}
	}
	return out, nil
}

// DoNotDisturb returns those of ids who do not want to be disturbed now.
// It checks no caller: chat's presence asks it for the states it sends to
// those who may see them.
func (s *Service) DoNotDisturb(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	all, err := s.kernel.Store().SettingsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	now := s.kernel.Now()
	var away []uuid.UUID
	for _, id := range ids {
		if notify.SettingsFor(all, id).Status(now).Active {
			away = append(away, id)
		}
	}
	return away, nil
}

// maxAvailability bounds one question, as in the API.
const maxAvailability = 100
