// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/deliverytest"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/digest"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/push"
)

// service is the module on its fakes, with push and mail configured.
func service(store *deliverytest.Store) *delivery.Service {
	o := deliverytest.NewOutside()
	return delivery.NewService(delivery.Ports{Store: store, Push: o, Presence: o, Mail: o.Mailer(), Directory: o, Messages: o})
}

func browser(t *testing.T) api.PushSubscriptionCreate {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	enc := base64.RawURLEncoding
	var body api.PushSubscriptionCreate
	body.Endpoint = "https://push.example.org/" + uuid.NewV7().String()
	body.Keys.P256dh, body.Keys.Auth = enc.EncodeToString(key.PublicKey().Bytes()), enc.EncodeToString(make([]byte, 16))
	return body
}

// settings are notification settings as notify answers them, with every
// field the contract requires.
func settings() api.NotificationSettings {
	return api.NotificationSettings{
		Level: api.NotificationLevelAll, Keywords: []string{}, TimeZone: "UTC", PushDelay: api.PushDelayImmediately,
		Schedule: api.NotificationSchedule{Days: []api.ScheduleDay{}}, Channels: []api.ChannelNotificationSettings{}, Reactions: api.ReactionNoticesActivity,
	}
}

// A change of the choice answers with the caller's notification settings,
// as notify answers them; a browser is subscribed, listed and removed.
func TestTheOperationsChangeTheChoiceAndAnswerTheSettings(t *testing.T) {
	asked := 0
	s := service(deliverytest.NewStore())
	h := httpapi.NewHandlers(push.NewService(s), digest.NewService(s), func(context.Context) (api.NotificationSettings, error) {
		asked++
		s := settings()
		s.Push = true
		return s, nil
	})
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleMember})
	res, err := h.TurnOnPush(ctx, api.TurnOnPushRequestObject{})
	apitest.Answer(t, res)
	if err != nil || !res.(api.TurnOnPush200JSONResponse).Push || asked != 1 {
		t.Fatalf("turn on: %+v, %v", res, err)
	}
	options, err := h.GetDeliveryOptions(ctx, api.GetDeliveryOptionsRequestObject{})
	apitest.Answer(t, options)
	if o := options.(api.GetDeliveryOptions200JSONResponse); err != nil || !o.Push || !o.Mail || o.PublicKey == nil {
		t.Errorf("options %+v, %v", options, err)
	}
	body := browser(t)
	created, err := h.CreatePushSubscription(ctx, api.CreatePushSubscriptionRequestObject{Body: &body})
	apitest.Answer(t, created)
	if err != nil {
		t.Fatal(err)
	}
	list, err := h.ListPushSubscriptions(ctx, api.ListPushSubscriptionsRequestObject{})
	apitest.Answer(t, list)
	if items := list.(api.ListPushSubscriptions200JSONResponse).Items; err != nil || len(items) != 1 || items[0].Endpoint != body.Endpoint {
		t.Errorf("list %+v, %v", list, err)
	}
	id := created.(api.CreatePushSubscription200JSONResponse).Id
	deletePushSubscription, err := h.DeletePushSubscription(ctx, api.DeletePushSubscriptionRequestObject{SubscriptionId: id})
	apitest.Answer(t, deletePushSubscription)
	if err != nil {
		t.Error(err)
	}
	deletePushSubscription, err = h.DeletePushSubscription(ctx, api.DeletePushSubscriptionRequestObject{SubscriptionId: id})
	apitest.Answer(t, deletePushSubscription)
	if status, ok := httpapi.Status(err); !ok || status != http.StatusNotFound {
		t.Errorf("removed twice: %d, %v", status, err)
	}
	setDigest, err := h.SetDigest(ctx, api.SetDigestRequestObject{Body: &api.DigestRequest{Hour: new(24)}})
	apitest.Answer(t, setDigest)
	if status, ok := httpapi.Status(err); !ok || status != http.StatusUnprocessableEntity || !httpapi.Detail(err) {
		t.Errorf("hour 24: %d, %v", status, err)
	}
}

// The push delay is chosen by its name, and a test push answers one
// result per browser.
func TestThePushDelayAndATestPush(t *testing.T) {
	store, o := deliverytest.NewStore(), deliverytest.NewOutside()
	s := delivery.NewService(delivery.Ports{Store: store, Push: o, Presence: o, Directory: o, Messages: o})
	h := httpapi.NewHandlers(push.NewService(s), digest.NewService(s), func(context.Context) (api.NotificationSettings, error) {
		return settings(), nil
	})
	me := uuid.NewV7()
	o.Contacts[me] = delivery.Contact{Language: "en", Role: identity.RoleMember}
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{UserID: me, Role: identity.RoleMember})
	setPushDelay, err := h.SetPushDelay(ctx, api.SetPushDelayRequestObject{Body: &api.PushDelayChange{Delay: api.PushDelayFiveMinutes}})
	apitest.Answer(t, setPushDelay)
	if err != nil {
		t.Fatal(err)
	}
	if c, err := store.ChoiceOf(t.Context(), me); err != nil || c.PushDelay != 5*time.Minute {
		t.Errorf("delay %v, %v", c.PushDelay, err)
	}
	body := browser(t)
	createPushSubscription, err := h.CreatePushSubscription(ctx, api.CreatePushSubscriptionRequestObject{Body: &body})
	apitest.Answer(t, createPushSubscription)
	if err != nil {
		t.Fatal(err)
	}
	res, err := h.SendTestPush(ctx, api.SendTestPushRequestObject{})
	apitest.Answer(t, res)
	if items := res.(api.SendTestPush200JSONResponse).Items; err != nil || len(items) != 1 || items[0].Status != api.PushTestDeviceStatusOk {
		t.Errorf("test push %+v, %v", res, err)
	}
}
