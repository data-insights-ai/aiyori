// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks

import (
	"context"
	"errors"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
)

// A workflow's call (integrations.Call) is a delivery of its endpoint:
// the worker sends the body the step built, signed with the workflow's
// secret and with the endpoint's bearer token, retries it as every
// delivery, and keeps the answer for the step, which CallSettled wakes.

// attemptCall sends a call once and keeps what the receiver answered,
// sealed as its body is. Each attempt checks the target again: a call to
// a host admins listed as internal fails for good once the workflow may
// no longer reach it.
func (s *Service) attemptCall(ctx context.Context, h integrations.Integration, d integrations.Delivery) integrations.Delivery {
	privileged, err := s.CallTarget(ctx, h)
	if _, refused := errors.AsType[*integrations.TargetRefused](err); refused {
		d.Status, d.NextAttemptAt, d.Error = egress.DeliveryFailed, nil, "the workflow may no longer reach this host"
		return d
	}
	if err != nil {
		return s.outcome(d, 0, err)
	}
	h.Privileged = privileged
	body, err := s.OpenCallBody(ctx, d)
	if err != nil {
		return s.outcome(d, 0, err)
	}
	resp, err := s.Send(ctx, h, body, d.ID)
	if err != nil {
		return s.outcome(d, resp.Status, err)
	}
	answer := []byte{} // answered, if with nothing the step can read
	if len(resp.Body) <= integrations.MaxAnswer {
		answer = resp.Body
	}
	sealed, err := s.SealAnswer(ctx, d, answer)
	if err != nil {
		return s.outcome(d, 0, err)
	}
	d = s.outcome(d, resp.Status, nil)
	d.Answer = sealed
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
