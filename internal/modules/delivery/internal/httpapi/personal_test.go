// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/deliverytest"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/httpapi"
)

// A person's export holds their choice and their browsers without the
// keys, as the contract describes them; their erasure forgets both after
// chat and notify erased theirs.
func TestThePersonalPartExportsAndErasesTheChoiceAndTheBrowsers(t *testing.T) {
	store := deliverytest.NewStore()
	person, now := uuid.NewV7(), time.Now().UTC()
	err := store.InTx(t.Context(), func(ctx context.Context, tx delivery.Store) error {
		if _, err := tx.LockChoice(ctx, person, now); err != nil {
			return err
		}
		return tx.SaveChoice(ctx, delivery.Choice{UserID: person, Push: true, DigestHour: 7}, now)
	})
	if err != nil {
		t.Fatal(err)
	}
	sub := delivery.Subscription{ID: uuid.NewV7(), UserID: person, Endpoint: "https://push.example.org/x", P256dh: []byte{1}, Auth: []byte{2}, CreatedAt: now}
	if _, err := store.SavePushSubscription(t.Context(), sub, 10); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ClaimPush(t.Context(), person, uuid.NewV7(), now); err != nil {
		t.Fatal(err)
	}
	part := httpapi.Personal(service(store))
	if part.Stage != module.StageData {
		t.Error("delivery only records the person; it erases with the data parts")
	}
	got := moduletest.Export(t, "delivery", part, person)
	if len(got.DeliveryChoice) != 1 || !got.DeliveryChoice[0].Push || got.DeliveryChoice[0].DigestHour == nil || *got.DeliveryChoice[0].DigestHour != 7 {
		t.Errorf("choice %+v", got.DeliveryChoice)
	}
	if len(got.PushSubscriptions) != 1 || got.PushSubscriptions[0].Endpoint != sub.Endpoint {
		t.Errorf("subscriptions %+v", got.PushSubscriptions)
	}
	if err := part.Erase(t.Context(), module.Erasure{Person: person}); err != nil {
		t.Fatal(err)
	}
	got = moduletest.Export(t, "delivery", part, person)
	if len(got.PushSubscriptions) != 0 || store.Pushed(person) != 0 || got.DeliveryChoice[0].Push || got.DeliveryChoice[0].DigestHour != nil {
		t.Errorf("after the erasure %+v, %+v", got.DeliveryChoice, got.PushSubscriptions)
	}
	if removed, err := part.Retain(t.Context(), module.Retention{Now: now}); err != nil || removed["pushSubscriptions"] != 0 {
		t.Errorf("retain %v, %v", removed, err)
	}
}
