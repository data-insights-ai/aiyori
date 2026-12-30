// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package push

import (
	"context"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"net/url"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
)

// maxRead is how many read alerts one push closes, which its payload has
// room for.
const maxRead = 20

// silentHosts are the push services whose browsers accept a push that
// shows nothing, within a budget: Chrome's and Firefox's. Apple's takes the
// permission of a site that sends one, so any other host gets none.
var silentHosts = []string{"fcm.googleapis.com", "updates.push.services.mozilla.com"}

// silent reports whether the subscription's browser may get a push that
// shows nothing.
func silent(sub delivery.Subscription) bool {
	u, err := url.Parse(sub.Endpoint)
	return err == nil && sub.Withdraws && slices.Contains(silentHosts, u.Hostname())
}

// Withdraw closes the alerts a person read on one device on their others
// (delivery.Withdrawals' job) and lowers the number on the app's icon
// there: one push that shows nothing, to each browser that may get one.
// What it does not reach is closed by the next alert, which names the read
// ones too (pushPayload), so nothing is tried again.
func (s *Service) Withdraw(ctx context.Context, userID uuid.UUID) error {
	if s.Push == nil {
		return nil
	}
	c, err := s.Store.ChoiceOf(ctx, userID)
	if err != nil || !c.Push {
		return err
	}
	read, err := s.Store.AlertsRead(ctx, userID, maxRead)
	if err != nil || len(read) == 0 {
		return err
	}
	subs, err := s.Store.PushSubscriptionsOf(ctx, userID)
	if err != nil {
		return err
	}
	if len(subs) > 0 && !slices.ContainsFunc(subs, silent) {
		return nil // nothing to count for
	}
	contact, err := s.Directory.Contact(ctx, userID)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(struct {
		Read []uuid.UUID `json:"read"`
		Open *int        `json:"open,omitempty"`
	}{read, s.open(ctx, userID, contact.Role)})
	if err != nil {
		return err
	}
	told := 0
	for _, sub := range subs {
		ok, err := s.withdrawFrom(ctx, sub, payload)
		if err != nil {
			s.Logger.WarnContext(ctx, "withdrawal failed", slog.String("user_id", userID.String()), slog.Any("error", err))
		}
		if ok {
			told++
		}
	}
	if told < len(subs) {
		return nil
	}
	return s.Store.ForgetAlerts(ctx, userID, read)
}

// withdrawFrom sends the withdrawal to one browser and says whether it
// went, or the browser is gone.
func (s *Service) withdrawFrom(ctx context.Context, sub delivery.Subscription, payload []byte) (bool, error) {
	if !silent(sub) {
		return false, nil
	}
	if claimed, err := s.Store.ClaimWithdrawal(ctx, sub.ID, s.Now()); err != nil || !claimed {
		return false, err
	}
	err := s.Push.Send(ctx, sub, payload)
	if errors.Is(err, delivery.ErrPushGone) {
		err = s.forget(ctx, sub)
	}
	return err == nil, err
}
