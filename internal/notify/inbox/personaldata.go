// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package inbox

import (
	"context"
	"iter"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
)

// exportPage is how many notifications NotificationsOf reads at once.
const exportPage = 500

// NotificationsOf returns every notification of a person, newest first,
// read a page at a time while the sequence is consumed, for their data
// export. It checks no caller; the asking module does.
func (s *Service) NotificationsOf(ctx context.Context, recipientID uuid.UUID) iter.Seq2[notify.Notification, error] {
	return func(yield func(notify.Notification, error) bool) {
		for before := uuid.Max(); ; {
			page, err := s.store.Notifications(ctx, recipientID, before, false, exportPage)
			if err != nil {
				yield(notify.Notification{}, err)
				return
			}
			for _, n := range page {
				if !yield(n, nil) {
					return
				}
			}
			if len(page) < exportPage {
				return
			}
			before = page[len(page)-1].ID
		}
	}
}

// Erase deletes a person's notifications, settings and overrides, when
// their account is deleted. It checks no caller.
func (s *Service) Erase(ctx context.Context, userID uuid.UUID) error {
	return s.store.EraseRecipient(ctx, userID)
}

// PruneChannel deletes the notifications about one conversation created
// before before, for a channel whose retention is shorter than the
// workspace's, a batch at a time like Prune. It checks no caller.
func (s *Service) PruneChannel(ctx context.Context, channelID uuid.UUID, before time.Time) (int, error) {
	total := 0
	for {
		n, err := s.store.PruneChannel(ctx, channelID, before, s.kernel.PruneBatch())
		total += n
		if err != nil || n < s.kernel.PruneBatch() {
			return total, err
		}
	}
}
