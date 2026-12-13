// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package preferences

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
)

// SetAppearOffline makes the caller appear offline to everyone else, or
// shows their presence again. It concerns their sessions alone: an API
// key keeps nobody online anyway. Others learn nothing of the choice:
// they see the caller offline, as when they are, and no availability
// event names it.
func (s *Service) SetAppearOffline(ctx context.Context, on bool) (Preferences, error) {
	me, err := notify.Caller(ctx)
	if err != nil {
		return Preferences{}, err
	}
	out, err := s.change(ctx, func(st *notify.Settings) { st.AppearOffline = on })
	if err == nil {
		s.kernel.PresenceNews(me)
	}
	return out, err
}

// AppearingOffline returns those of ids who appear offline. It checks no
// caller: chat asks it for the people whose presence it tells.
func (s *Service) AppearingOffline(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	all, err := s.kernel.Store().SettingsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	var out []uuid.UUID
	for _, id := range ids {
		if all[id].AppearOffline {
			out = append(out, id)
		}
	}
	return out, nil
}
