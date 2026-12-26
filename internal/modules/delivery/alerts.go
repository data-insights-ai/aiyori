// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package delivery

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
)

// The pushes that show nothing but close alerts read elsewhere. Browsers
// allow few (docs/explanation/notifications.md): Firefox ends a
// subscription that sent more than its quota, 3 when the last visit was
// three days before, and Chrome then shows a notice of its own.
const (
	// WithdrawalsPerWindow is how many each browser gets; the count starts
	// again WithdrawalWindow after the last, once the browser was opened
	// since.
	WithdrawalsPerWindow = 2
	WithdrawalWindow     = 24 * time.Hour
	// WithdrawalFresh is how lately the browser must have been opened (its
	// subscription renewed) to get one.
	WithdrawalFresh = 3 * 24 * time.Hour
	// AlertRetention is how long an alert is remembered to be closed.
	AlertRetention = 7 * 24 * time.Hour
)

// Alert is the last push about a conversation, which its browsers show:
// the message it opens, and its thread or none for the main view.
type Alert struct {
	// ID is the push's own: a message may alert more than once, as for
	// each fold of reactions to it.
	ID           uuid.UUID
	UserID       uuid.UUID
	ChannelID    uuid.UUID
	ThreadRootID uuid.UUID
	MessageID    uuid.UUID
}

// AlertStore keeps the alerts push shows and which of them were read.
type AlertStore interface {
	// ShowAlert records the alert, in place of the conversation's last.
	ShowAlert(ctx context.Context, a Alert, at time.Time) error
	// HasAlert says whether ReadAlert would mark one.
	HasAlert(ctx context.Context, seen notify.Seen) (bool, error)
	// ReadAlert marks the conversation's alert read when seen covers it,
	// and says whether it did.
	ReadAlert(ctx context.Context, seen notify.Seen, at time.Time) (bool, error)
	// AlertsRead lists the ids of at most limit of the person's
	// alerts that were read, latest first, until ForgetAlerts.
	AlertsRead(ctx context.Context, userID uuid.UUID, limit int) ([]uuid.UUID, error)
	ForgetAlerts(ctx context.Context, userID uuid.UUID, ids []uuid.UUID) error
	// ClaimWithdrawal counts one more push that shows nothing to the
	// browser; false when it may get none (WithdrawalsPerWindow).
	ClaimWithdrawal(ctx context.Context, subscriptionID uuid.UUID, at time.Time) (bool, error)
	// PruneAlerts forgets at most limit of the alerts shown before before
	// and returns how many.
	PruneAlerts(ctx context.Context, before time.Time, limit int) (int, error)
}

// Withdrawals queues the closing of a person's read alerts on their
// browsers: a River job shortly after, which readings within seconds
// share; inside Store.InTx it commits with the reading's mark.
type Withdrawals interface {
	Withdraw(ctx context.Context, userID uuid.UUID) error
}

// Read implements notify.Delivery: it marks the alert read that seen
// covers and queues the closing on the person's other devices.
func (s *Service) Read(ctx context.Context, seen notify.Seen) error {
	if s.Push == nil || s.Withdrawals == nil {
		return nil
	}
	// Most readings find no alert and cost no transaction.
	if has, err := s.Store.HasAlert(ctx, seen); err != nil || !has {
		return err
	}
	return s.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		marked, err := tx.ReadAlert(ctx, seen, s.Now())
		if err != nil || !marked {
			return err
		}
		return s.Withdrawals.Withdraw(ctx, seen.UserID)
	})
}
