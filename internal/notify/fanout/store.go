// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package fanout

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Store is what stores and settles notifications on delivery, beside notify.Store;
// internal/notify/postgres implements it.
type Store interface {
	notify.Store

	// InsertNotification stores n; false when its request reached the
	// recipient before.
	InsertNotification(ctx context.Context, n notify.Notification) (bool, error)
	// HasUnread reports whether the recipient has an unread notification of
	// the conversation or thread f names (both zero: any), without a
	// transaction.
	HasUnread(ctx context.Context, recipientID uuid.UUID, f notify.Filter) (bool, error)
	// MarkSeen marks read what the person saw by reading the conversation:
	// notifications about messages shown in it, up to and including UpTo.
	MarkSeen(ctx context.Context, s notify.Seen, at time.Time) (int, error)
	// MarkGone marks read the unread notifications g names and returns
	// their recipients, each once.
	MarkGone(ctx context.Context, g notify.Gone, at time.Time) ([]uuid.UUID, error)
	// RequestNotification is the recipient's notification of a request;
	// ErrNotFound when there is none.
	RequestNotification(ctx context.Context, recipientID, requestID uuid.UUID) (notify.Notification, error)
	// LockRequest holds the notifications of a request against other
	// deliveries of it until the transaction ends; only inside InTx.
	LockRequest(ctx context.Context, requestID uuid.UUID) error
	// SetActor names who a notification is from now.
	SetActor(ctx context.Context, id, actorID uuid.UUID) error
	// DeleteNotification deletes one notification.
	DeleteNotification(ctx context.Context, id uuid.UUID) error
}
