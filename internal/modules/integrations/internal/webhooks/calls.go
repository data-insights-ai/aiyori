// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks

import (
	"context"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
)

// A workflow's call (integrations.Call) is a delivery of its endpoint:
// the worker sends the body the step built, signed with the workflow's
// secret and with the endpoint's bearer token, retries it as every
// delivery, and keeps the answer for the step, which CallSettled wakes.

// attemptCall sends a call once and keeps what the receiver answered.
func (s *Service) attemptCall(ctx context.Context, h integrations.Integration, d integrations.Delivery) integrations.Delivery {
	resp, err := s.Send(ctx, h, d.Body, d.ID)
	if err != nil {
		return s.outcome(d, resp.Status, err)
	}
	d = s.outcome(d, resp.Status, nil)
	if len(resp.Body) <= integrations.MaxAnswer {
		d.Answer = resp.Body
	}
	if d.Answer == nil {
		d.Answer = []byte{} // answered, if with nothing the step can read
	}
	return d
}

// settledEvent tells the workflows module that a call ended for good;
// false while it is retried.
func settledEvent(h integrations.Integration, d integrations.Delivery) (integrations.Event, bool) {
	if h.Kind != integrations.KindEndpoint || d.Status == egress.DeliveryPending {
		return integrations.Event{}, false
	}
	return integrations.SettledEvent(h, d), true
}
