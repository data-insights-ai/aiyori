// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package inbox

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Store is what the inbox keeps of the notifications themselves, beside notify.Store;
// internal/notify/postgres implements it.
type Store interface {
	notify.Store

	// Notifications lists a recipient's notifications older than the
	// cursor id, newest first.
	Notifications(ctx context.Context, recipientID, before uuid.UUID, unreadOnly bool, limit int) ([]notify.Notification, error)
	// UnreadOf lists a recipient's unread notifications, newest first:
	// with reactions their entries about reactions alone, without them all
	// others, so neither crowds out the other.
	UnreadOf(ctx context.Context, recipientID uuid.UUID, reactions bool, limit int) ([]notify.Notification, error)
	// UnreadCount counts a recipient's unread notifications up to 100.
	UnreadCount(ctx context.Context, recipientID uuid.UUID) (int, error)
	// MarkRead marks one notification of the recipient read; ErrNotFound
	// when they have none with the id.
	MarkRead(ctx context.Context, recipientID, id uuid.UUID, at time.Time) error
	// MarkAllRead marks the recipient's unread notifications that match
	// the filter read and says how many.
	MarkAllRead(ctx context.Context, recipientID uuid.UUID, f notify.Filter, at time.Time) (int, error)
	// Prune deletes at most limit of the notifications read before
	// readBefore or created before createdBefore, and returns how many.
	Prune(ctx context.Context, readBefore, createdBefore time.Time, limit int) (int, error)
	// PruneChannel deletes at most limit of the notifications about the
	// conversation created before before, and returns how many.
	PruneChannel(ctx context.Context, channelID uuid.UUID, before time.Time, limit int) (int, error)
	// EraseRecipient deletes a person's notifications, settings and
	// overrides.
	EraseRecipient(ctx context.Context, userID uuid.UUID) error
}
