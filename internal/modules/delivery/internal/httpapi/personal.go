// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Personal is the module's part of a person's data: their choice of push
// and digest (deliveryChoice) and the browsers they subscribed
// (pushSubscriptions, without their keys), forgotten with the account;
// the retention deletes the subscriptions no browser renewed and the
// record of pushes that went. It erases after chat and notify
// (StageData): it only records the person and sends to them, never as
// them.
func Personal(s *delivery.Service) module.Personal {
	return module.Personal{
		Stage: module.StageData,
		Erase: func(ctx context.Context, e module.Erasure) error { return s.Erase(ctx, e.Person) },
		Export: func(ctx context.Context, me uuid.UUID) (func(module.ExportWriter), error) {
			choice, subs, err := s.Export(ctx, me)
			return func(w module.ExportWriter) {
				w.Items("deliveryChoice", module.All([]notify.DeliveryView{choice}, exportedChoice))
				w.Items("pushSubscriptions", module.All(subs, exportedSubscription))
			}, err
		},
		Retain: func(ctx context.Context, _ module.Retention) (module.Removed, error) {
			subs, pushes, err := s.Prune(ctx)
			return module.Removed{"pushSubscriptions": subs, "pushesSent": pushes}, err
		},
	}
}

func exportedChoice(v notify.DeliveryView) api.ExportedDeliveryChoice {
	out := api.ExportedDeliveryChoice{Push: v.Push, DigestConfirmed: v.DigestConfirmed}
	if v.MissedEvery > 0 {
		out.Missed = new(api.MissedMail(notify.MissedName(v.MissedEvery)))
	}
	if v.DigestHour >= 0 {
		out.DigestHour = new(v.DigestHour)
	}
	if !v.MailRefusedAt.IsZero() {
		out.MailRefusedAt = new(v.MailRefusedAt)
	}
	return out
}

func exportedSubscription(sub delivery.Subscription) api.ExportedPushSubscription {
	return api.ExportedPushSubscription{Endpoint: sub.Endpoint, CreatedAt: sub.CreatedAt, RenewedAt: sub.RenewedAt}
}
