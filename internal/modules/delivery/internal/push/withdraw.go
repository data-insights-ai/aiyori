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

// readPaths are the pages of the alerts read since a push last told of
// them, by which the worker finds and closes them (closeRead); messages are
// the ids to forget once it was told.
func (s *Service) readPaths(ctx context.Context, userID uuid.UUID) (paths []string, messages []uuid.UUID, err error) {
	messages, err = s.Store.AlertsRead(ctx, userID, maxRead)
	for _, id := range messages {
		paths = append(paths, messagePath(id))
	}
	return paths, messages, err
}

// Withdraw closes the alerts a person read on one device on their others
// (delivery.Withdrawals' job): one push that shows nothing, to each browser
// that may get one. What it does not reach is closed by the next alert,
// which names the read ones too (pushPayload), so nothing is tried again.
func (s *Service) Withdraw(ctx context.Context, userID uuid.UUID) error {
	if s.Push == nil {
		return nil
	}
	c, err := s.Store.ChoiceOf(ctx, userID)
	if err != nil || !c.Push {
		return err
	}
	paths, messages, err := s.readPaths(ctx, userID)
	if err != nil || len(paths) == 0 {
		return err
	}
	subs, err := s.Store.PushSubscriptionsOf(ctx, userID)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(struct {
		Read []string `json:"read"`
	}{paths})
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
	return s.Store.ForgetAlerts(ctx, userID, messages)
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
