// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package push_test

import (
	"context"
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

// alerted pushes a direct message to anna and returns its id.
func (h *harness) alerted(o *deliverytest.Outside, anna, dm uuid.UUID) uuid.UUID {
	h.t.Helper()
	_, ben := h.Person()
	r := h.Message(dm, ben, notify.Recipient{UserID: anna, Source: notify.SourceDirect})
	h.Deliver(r)
	h.SendPushes()
	if len(o.Pushed()) == 0 {
		h.t.Fatal("no alert was pushed")
	}
	return r.MessageID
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
	message := h.alerted(o, anna, dm)

	h.Deliver(notify.Seen{UserID: anna, ChannelID: h.Channel(anna), UpTo: uuid.Max()})
	if got, _ := h.withdraw(o); got != nil {
		t.Errorf("reading another conversation withdrew from %v", got)
	}
	h.Deliver(notify.Seen{UserID: anna, ChannelID: dm, UpTo: message})
	got, payload := h.withdraw(o)
	if !slices.Equal(got, []string{chrome, firefox}) {
		t.Errorf("withdrew from %v, want the browsers that may show nothing for a push", got)
	}
	if payload != `{"read":["/messages/`+message.String()+`"]}` {
		t.Errorf("payload %s", payload)
	}
	h.Deliver(notify.Seen{UserID: anna, ChannelID: dm, UpTo: message})
	if got, _ := h.withdraw(o); got != nil {
		t.Errorf("read again, withdrew again from %v", got)
	}
}

// An alert names the ones read before it, which reaches Safari too and
// costs no browser's budget; once told, they are forgotten.
func TestTheNextAlertClosesTheReadOnes(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	_, anna := h.reader(o, safari, chrome)
	dm, other := h.Channel(anna), h.Channel(anna)
	message := h.alerted(o, anna, dm)
	h.Deliver(notify.Seen{UserID: anna, ChannelID: dm, UpTo: message})
	h.withdraw(o)

	_, ben := h.Person()
	for i, want := range []bool{true, false} {
		h.Deliver(h.Message(other, ben, notify.Recipient{UserID: anna, Source: notify.SourceDirect}))
		h.SendPushes()
		pushed := o.Pushed()
		if len(pushed) != 2 {
			t.Fatalf("alert %d pushed %+v", i, pushed)
		}
		for _, p := range pushed {
			if strings.Contains(p.Payload, `"read":["/messages/`+message.String()+`"]`) != want {
				t.Errorf("alert %d to %s: %s", i, p.Endpoint, p.Payload)
			}
		}
	}
}

func TestABrowserGetsFewWithdrawals(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	_, anna := h.reader(o, chrome, safari)
	sent := 0
	for range delivery.WithdrawalsPerWindow + 2 {
		dm := h.Channel(anna)
		h.Deliver(notify.Seen{UserID: anna, ChannelID: dm, UpTo: h.alerted(o, anna, dm)})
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
	message := h.alerted(o, anna, dm)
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

// With one browser there is no other device to close an alert on, and
// with push off nothing goes.
func TestNothingToWithdraw(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	_, anna := h.reader(o, chrome)
	dm := h.Channel(anna)
	h.Deliver(notify.Seen{UserID: anna, ChannelID: dm, UpTo: h.alerted(o, anna, dm)})
	if got := o.Withdrawing(); got != nil {
		t.Errorf("one browser queued %v", got)
	}
	ctx, bob := h.reader(o, "https://fcm.googleapis.com/fcm/send/b1", "https://fcm.googleapis.com/fcm/send/b2")
	dm = h.Channel(bob)
	h.Deliver(notify.Seen{UserID: bob, ChannelID: dm, UpTo: h.alerted(o, bob, dm)})
	if err := h.service.SetPush(ctx, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := h.withdraw(o); got != nil {
		t.Errorf("push off, withdrew from %v", got)
	}
}
