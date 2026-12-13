// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package push

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
)

// TestStatus is how a test push went to one browser.
type TestStatus string

// A test push was taken by the push service, refused for now, or the push
// service no longer knows the browser, which is removed.
const (
	TestOK      TestStatus = "ok"
	TestFailed  TestStatus = "failed"
	TestExpired TestStatus = "expired"
)

// TestResult is a test push's outcome for one subscription.
type TestResult struct {
	SubscriptionID uuid.UUID
	Status         TestStatus
}

// SendTest sends one push to each of the caller's browsers now, whether
// push is on or off and whatever their presence, so they can see that a
// device alerts, and reports how each went. It claims nothing: a test is
// no news. A person sends a few a minute (TestPushes), as each is a push
// to up to 10 browsers and a push service may throttle the
// server's VAPID key for many; more fail with delivery.ErrRateLimited. A
// failure of a push service is a result, not an error.
func (s *Service) SendTest(ctx context.Context) ([]TestResult, error) {
	me, err := delivery.Caller(ctx)
	if err != nil {
		return nil, err
	}
	if s.Push == nil {
		return nil, fmt.Errorf("%w: push: this server sends no web push", delivery.ErrConflict)
	}
	ok, _, err := s.TestPushes.Allow(ctx, "test-push:"+me.String())
	if err != nil {
		return nil, fmt.Errorf("test push limit: %w", err)
	}
	if !ok {
		return nil, delivery.ErrRateLimited
	}
	c, err := s.Directory.Contact(ctx, me)
	if err != nil {
		return nil, err
	}
	subs, err := s.Store.PushSubscriptionsOf(ctx, me)
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(struct {
		Title string `json:"title"`
		Body  string `json:"body"`
		URL   string `json:"url"`
		Tag   string `json:"tag"`
	}{"Aiyori", texts.Say(c.Language, "push.test"), "/settings/notifications", "test"})
	if err != nil {
		return nil, err
	}
	out := make([]TestResult, len(subs))
	for i, sub := range subs {
		out[i] = TestResult{SubscriptionID: sub.ID, Status: TestOK}
		switch err := s.Push.Send(ctx, sub, payload); {
		case errors.Is(err, delivery.ErrPushGone):
			out[i].Status = TestExpired
			if err := s.forget(ctx, sub); err != nil {
				return nil, err
			}
		case err != nil:
			out[i].Status = TestFailed
			// The sender keeps the endpoint out of err.
			s.Logger.InfoContext(ctx, "test push failed", slog.String("user_id", me.String()),
				slog.String("subscription_id", sub.ID.String()), slog.Any("error", err))
		}
	}
	return out, nil
}
