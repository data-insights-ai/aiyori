// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package push_test

import (
	"context"
	"encoding/json/v2"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/deliverytest"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

const (
	chrome  = "https://fcm.googleapis.com/fcm/send/laptop"
	firefox = "https://updates.push.services.mozilla.com/wpush/v2/desk"
	safari  = "https://web.push.apple.com/phone"
	before  = "https://fcm.googleapis.com/fcm/send/before"
)

// reader is a person with a browser at each endpoint; the one at before
// runs a release that shows every push.
func (h *harness) reader(o *deliverytest.Outside, endpoints ...string) (context.Context, uuid.UUID) {
	h.t.Helper()
	ctx, anna := h.Person()
	o.Contacts[anna] = delivery.Contact{Language: "en"}
	for _, e := range endpoints {
		in := browser(h.t, e)
		in.Withdraws = e != before
		if _, err := h.service.Subscribe(ctx, in); err != nil {
			h.t.Fatal(err)
		}
	}
	if err := h.service.SetPush(ctx, true); err != nil {
		h.t.Fatal(err)
	}
	return ctx, anna
}

// alerted pushes a direct message to anna and returns its id and the
// alert's.
func (h *harness) alerted(o *deliverytest.Outside, anna, dm uuid.UUID) (message uuid.UUID, alert string) {
	h.t.Helper()
	_, ben := h.Person()
	r := h.Message(dm, ben, notify.Recipient{UserID: anna, Source: notify.SourceDirect})
	h.Deliver(r)
	h.SendPushes()
	pushed := o.Pushed()
	if len(pushed) == 0 {
		h.t.Fatal("no alert was pushed")
	}
	return r.MessageID, told(h.t, pushed[0]).ID
}

// payload is what a push names of alerts.
type payload struct {
	ID   string   `json:"id"`
	Read []string `json:"read"`
	Open *int     `json:"open"`
}

func told(t *testing.T, p deliverytest.Pushed) payload {
	t.Helper()
	var out payload
	if err := json.Unmarshal([]byte(p.Payload), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// withdraw runs the jobs the readings queued and returns whom the pushes
// went to.
func (h *harness) withdraw(o *deliverytest.Outside) (endpoints []string, payload string) {
	h.t.Helper()
	for _, id := range o.Withdrawing() {
		if err := h.service.Withdraw(h.t.Context(), id); err != nil {
			h.t.Fatal(err)
		}
	}
	for _, p := range o.Pushed() {
		endpoints, payload = append(endpoints, p.Endpoint), p.Payload
	}
	slices.Sort(endpoints)
	return endpoints, payload
}

func TestReadingClosesTheAlertsOnTheOtherDevices(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	_, anna := h.reader(o, chrome, firefox, safari, before)
	dm := h.Channel(anna)
	message, alert := h.alerted(o, anna, dm)

	h.Deliver(notify.Seen{UserID: anna, ChannelID: h.Channel(anna), UpTo: uuid.Max()})
	if got, _ := h.withdraw(o); got != nil {
		t.Errorf("reading another conversation withdrew from %v", got)
	}
	h.Deliver(notify.Seen{UserID: anna, ChannelID: dm, UpTo: message})
	got, payload := h.withdraw(o)
	if !slices.Equal(got, []string{chrome, firefox}) {
		t.Errorf("withdrew from %v, want the browsers that may show nothing for a push", got)
	}
	if payload != `{"read":["`+alert+`"],"open":0}` {
		t.Errorf("payload %s", payload)
	}
	h.Deliver(notify.Seen{UserID: anna, ChannelID: dm, UpTo: message})
	if got, _ := h.withdraw(o); got != nil {
		t.Errorf("read again, withdrew again from %v", got)
	}
}

// A push brings the number for the app's icon: what asks for the person,
// and no channel that is only unread. Reading lowers it on the others.
func TestAPushCountsWhatAsksForThePerson(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	_, anna := h.reader(o, chrome)
	dm := h.Channel(anna)
	h.Conversations.Pending = []notify.Conversation{{ChannelID: dm, Direct: true}, {ChannelID: h.Channel(anna)}}
	h.Conversations.Threads = []notify.Thread{{ChannelID: h.Channel(anna), RootID: uuid.NewV7(), Unread: 4}}
	_, ben := h.Person()
	message := h.Message(dm, ben, notify.Recipient{UserID: anna, Source: notify.SourceDirect})
	h.Deliver(message)
	h.SendPushes()
	pushed := o.Pushed()
	if len(pushed) != 1 {
		t.Fatalf("pushed %+v", pushed)
	}
	if got := told(t, pushed[0]).Open; got == nil || *got != 2 {
		t.Errorf("payload %s, want the direct conversation and the thread counted", pushed[0].Payload)
	}

	h.Conversations.Pending = nil
	h.Deliver(notify.Seen{UserID: anna, ChannelID: dm, UpTo: message.MessageID})
	_, payload := h.withdraw(o)
	if !strings.HasSuffix(payload, `"open":1}`) {
		t.Errorf("payload %s, want the thread alone counted", payload)
	}
}

// An alert names the ones read before it, which reaches Safari too and
// costs no browser's budget; once each browser was told, they are
// forgotten.
func TestTheNextAlertClosesTheReadOnes(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	_, anna := h.reader(o, safari, chrome)
	dm := h.Channel(anna)
	message, alert := h.alerted(o, anna, dm)
	h.Deliver(notify.Seen{UserID: anna, ChannelID: dm, UpTo: message})
	h.withdraw(o)

	_, ben := h.Person()
	next := func(name string, browsers int, want ...string) {
		t.Helper()
		h.Deliver(h.Message(h.Channel(anna), ben, notify.Recipient{UserID: anna, Source: notify.SourceDirect}))
		pending := h.Pending
		h.Pending = nil
		for _, e := range pending {
			raw, err := e.Payload()
			if err != nil {
				t.Fatal(err)
			}
			_ = h.Hear(t.Context(), e.Type, raw) // fails while a push service does
		}
		pushed := o.Pushed()
		if len(pushed) != browsers {
			t.Fatalf("%s: pushed %+v", name, pushed)
		}
		for _, p := range pushed {
			if got := told(t, p).Read; !slices.Equal(got, want) {
				t.Errorf("%s, to %s: closes %v, want %v", name, p.Endpoint, got, want)
			}
		}
	}
	o.Failing[safari] = true
	next("one push service fails", 1, alert)
	o.Failing[safari] = false
	next("both told", 2, alert)
	next("after that", 2)
}

// Each fold of reactions alerts of the same message again: the alert it
// shows is not one of the read ones it closes.
func TestAnAlertDoesNotCloseItself(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	_, anna := h.reader(o, safari)
	a := delivery.Alert{ID: uuid.NewV7(), UserID: anna, ChannelID: h.Channel(anna), MessageID: uuid.NewV7()}
	if err := h.Choices.ShowAlert(t.Context(), a, h.Now); err != nil {
		t.Fatal(err)
	}
	h.Deliver(notify.Seen{UserID: anna, ChannelID: a.ChannelID, UpTo: a.MessageID})
	_, ben := h.Person()
	r := h.Message(a.ChannelID, ben, notify.Recipient{UserID: anna, Source: notify.SourceDirect})
	r.MessageID = a.MessageID
	h.Deliver(r)
	h.SendPushes()
	pushed := o.Pushed()
	if len(pushed) != 1 {
		t.Fatalf("pushed %+v", pushed)
	}
	got := told(t, pushed[0])
	if got.ID == a.ID.String() || !slices.Equal(got.Read, []string{a.ID.String()}) {
		t.Errorf("alert %s closes %v, want only the one before it, %s", got.ID, got.Read, a.ID)
	}
	if has, err := h.Choices.HasAlert(t.Context(), notify.Seen{UserID: anna, ChannelID: a.ChannelID, UpTo: a.MessageID}); err != nil || !has {
		t.Errorf("the new alert was forgotten with the old one: %v, %v", has, err)
	}
}

func TestABrowserGetsFewWithdrawals(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	_, anna := h.reader(o, chrome, safari)
	sent := 0
	for range delivery.WithdrawalsPerWindow + 2 {
		dm := h.Channel(anna)
		h.Deliver(notify.Seen{UserID: anna, ChannelID: dm, UpTo: first(h.alerted(o, anna, dm))})
		got, _ := h.withdraw(o)
		sent += len(got)
	}
	if sent != delivery.WithdrawalsPerWindow {
		t.Errorf("%d withdrawals, want %d", sent, delivery.WithdrawalsPerWindow)
	}
}

func TestAWithdrawalFromAGoneBrowserForgetsIt(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	ctx, anna := h.reader(o, chrome, firefox)
	dm := h.Channel(anna)
	message, _ := h.alerted(o, anna, dm)
	o.Gone[chrome] = true
	h.Deliver(notify.Seen{UserID: anna, ChannelID: dm, UpTo: message})
	if got, _ := h.withdraw(o); !slices.Equal(got, []string{firefox}) {
		t.Errorf("withdrew from %v", got)
	}
	subs, err := h.service.Subscriptions(ctx)
	if err != nil || len(subs) != 1 || subs[0].Endpoint != firefox {
		t.Errorf("left %+v, %v", subs, err)
	}
}

// The phone is often the only browser with push, and they read on a laptop
// without it.
func TestReadingOnADeviceWithoutPushClosesTheOnlyAlert(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	_, anna := h.reader(o, chrome)
	dm := h.Channel(anna)
	h.Deliver(notify.Seen{UserID: anna, ChannelID: dm, UpTo: first(h.alerted(o, anna, dm))})
	if got, _ := h.withdraw(o); !slices.Equal(got, []string{chrome}) {
		t.Errorf("withdrew from %v", got)
	}
}

func TestWithPushOffNothingIsWithdrawn(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	ctx, bob := h.reader(o, chrome)
	dm := h.Channel(bob)
	h.Deliver(notify.Seen{UserID: bob, ChannelID: dm, UpTo: first(h.alerted(o, bob, dm))})
	if err := h.service.SetPush(ctx, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := h.withdraw(o); got != nil {
		t.Errorf("push off, withdrew from %v", got)
	}
}

func first(message uuid.UUID, _ string) uuid.UUID { return message }
