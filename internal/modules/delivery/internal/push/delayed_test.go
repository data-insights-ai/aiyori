// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package push_test

import (
	"errors"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/deliverytest"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
)

// attended delivers a direct message from ben to anna while anna uses
// Aiyori: nothing goes now, one push is scheduled. It returns it and the
// message's id.
func (h *harness) attended(o *deliverytest.Outside, anna, ben, dm uuid.UUID, source notify.Source) (deliverytest.Scheduled, uuid.UUID) {
	h.t.Helper()
	o.AtScreen = []uuid.UUID{anna}
	r := h.Message(dm, ben, notify.Recipient{UserID: anna, Source: source})
	h.Deliver(r)
	h.SendPushes()
	o.AtScreen = nil
	if pushed := o.Pushed(); len(pushed) != 0 {
		h.t.Fatalf("pushed at once while attending: %+v", pushed)
	}
	later := o.Scheduled()
	if len(later) != 1 {
		h.t.Fatalf("scheduled %+v", later)
	}
	return later[0], r.MessageID
}

// A notification still unread after the push delay goes to all the
// person's browsers, even while they still use Aiyori; read before, it
// does not. The default delay is two minutes.
func TestAnUnreadNotificationReachesTheOtherDevicesAfterTheDelay(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	ctx, anna, endpoint := h.pushPerson(o, "en")
	_, ben := h.Person()
	o.Accounts[ben] = delivery.Actor{Name: "Ben Berger", Kind: identity.KindPerson}
	dm := h.Channel(anna, ben)
	if v := h.View(ctx); v.PushDelay != delivery.DefaultPushDelay {
		t.Errorf("default delay %v", v.PushDelay)
	}

	job, _ := h.attended(o, anna, ben, dm, notify.SourceDirect)
	if !job.At.Equal(h.Now.Add(2 * time.Minute)) {
		t.Errorf("scheduled at %v, want two minutes after %v", job.At, h.Now)
	}
	h.Now = job.At
	o.AtScreen = []uuid.UUID{anna} // attending no longer holds it back
	if err := h.service.Delayed(t.Context(), job.Payload); err != nil {
		t.Fatal(err)
	}
	if pushed := o.Pushed(); len(pushed) != 1 || pushed[0].Endpoint != endpoint || !strings.HasPrefix(pushed[0].Payload, `{"title":"Ben Berger"`) {
		t.Errorf("pushed %+v, want one push that names Ben", pushed)
	}
	if err := h.service.Delayed(t.Context(), job.Payload); err != nil || len(o.Pushed()) != 0 {
		t.Errorf("a job that ran twice pushed again: %v", err)
	}

	job, message := h.attended(o, anna, ben, dm, notify.SourceDirect)
	o.Read[[2]uuid.UUID{anna, message}] = true
	if err := h.service.Delayed(t.Context(), job.Payload); err != nil || len(o.Pushed()) != 0 {
		t.Errorf("a message read before the delay was pushed: %v", err)
	}
	if !strings.Contains(h.Logs.String(), "reason=read") {
		t.Errorf("no drop logged for read: %s", h.Logs)
	}
}

// A notification read in the inbox before the delay ends is not pushed.
func TestANotificationReadBeforeTheDelayIsNotPushed(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	ctx, anna, _ := h.pushPerson(o, "en")
	_, ben := h.Person()
	job, _ := h.attended(o, anna, ben, h.Channel(anna, ben), notify.SourceMention)
	page, err := h.Parts.Inbox.Notifications(ctx, uuid.Max(), false, 10)
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("inbox %+v, %v", page, err)
	}
	if err := h.Parts.Inbox.MarkRead(ctx, page.Items[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := h.service.Delayed(t.Context(), job.Payload); err != nil || len(o.Pushed()) != 0 {
		t.Errorf("a read notification was pushed: %v", err)
	}
}

// A person who chose no delay gets every push at once, attending or not;
// a longer delay waits longer.
func TestThePushDelayIsThePersonsChoice(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	ctx, anna, _ := h.pushPerson(o, "en")
	_, ben := h.Person()
	dm := h.Channel(anna, ben)
	if err := h.service.SetPushDelay(ctx, 5*time.Minute); err != nil {
		t.Fatal(err)
	}
	if job, _ := h.attended(o, anna, ben, dm, notify.SourceDirect); !job.At.Equal(h.Now.Add(5 * time.Minute)) {
		t.Errorf("scheduled at %v", job.At)
	}
	if err := h.service.SetPushDelay(ctx, 0); err != nil {
		t.Fatal(err)
	}
	o.AtScreen = []uuid.UUID{anna}
	h.Deliver(h.Message(dm, ben, notify.Recipient{UserID: anna, Source: notify.SourceDirect}))
	h.SendPushes()
	if pushed, later := o.Pushed(), o.Scheduled(); len(pushed) != 1 || len(later) != 0 {
		t.Errorf("with no delay: pushed %d, scheduled %d", len(pushed), len(later))
	}
}

// A delayed push that waited past the push's age or names nobody is
// dropped.
func TestADelayedPushTooOldOrMalformedIsDropped(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	_, anna, _ := h.pushPerson(o, "en")
	_, ben := h.Person()
	job, _ := h.attended(o, anna, ben, h.Channel(anna, ben), notify.SourceDirect)
	h.Now = h.Now.Add(delivery.PushMaxAge + time.Minute)
	if err := h.service.Delayed(t.Context(), job.Payload); err != nil || len(o.Pushed()) != 0 {
		t.Errorf("a stale delayed push went: %v", err)
	}
	if err := h.service.Delayed(t.Context(), []byte(`{}`)); err == nil {
		t.Error("a delayed push without its person")
	}
}

// A test push goes to every browser now, push on or off, and says how
// each went: a gone browser is removed.
func TestATestPushReportsEachBrowser(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	ctx, anna, first := h.pushPerson(o, "de")
	failing, gone := "https://push.example.org/failing", "https://push.example.org/gone"
	for _, e := range []string{failing, gone} {
		if _, err := h.service.Subscribe(ctx, browser(t, e)); err != nil {
			t.Fatal(err)
		}
	}
	o.Failing[failing], o.Gone[gone] = true, true
	if err := h.service.SetPush(ctx, false); err != nil {
		t.Fatal(err)
	}
	o.AtScreen = []uuid.UUID{anna}
	results, err := h.service.SendTest(ctx)
	if err != nil || len(results) != 3 {
		t.Fatalf("results %+v, %v", results, err)
	}
	subs, _ := h.Choices.PushSubscriptionsOf(t.Context(), anna)
	if len(subs) != 2 {
		t.Errorf("the gone browser stays: %+v", subs)
	}
	count := map[string]int{}
	for _, r := range results {
		count[string(r.Status)]++
	}
	if count["ok"] != 1 || count["failed"] != 1 || count["expired"] != 1 {
		t.Errorf("results %+v", results)
	}
	pushed := o.Pushed()
	if len(pushed) != 1 || pushed[0].Endpoint != first || !strings.Contains(pushed[0].Payload, "Benachrichtigungen erreichen dieses Gerät.") {
		t.Errorf("pushed %+v", pushed)
	}
}

// Mute and do not disturb turned on while a push waits hold it back when
// it is due, as they would have when it came; each drop is logged.
func TestADelayedPushHonoursMuteAndDoNotDisturbTurnedOnMeanwhile(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	ctx, anna, _ := h.pushPerson(o, "en")
	_, ben := h.Person()
	dm := h.Channel(anna, ben)

	job, _ := h.attended(o, anna, ben, dm, notify.SourceDirect)
	if _, err := h.Parts.Preferences.SetChannel(ctx, notify.ChannelSettings{ChannelID: dm, Muted: true}); err != nil {
		t.Fatal(err)
	}
	h.Now = job.At
	if err := h.service.Delayed(t.Context(), job.Payload); err != nil || len(o.Pushed()) != 0 {
		t.Errorf("a push muted meanwhile went: %v", err)
	}
	if _, err := h.Parts.Preferences.SetChannel(ctx, notify.ChannelSettings{ChannelID: dm}); err != nil {
		t.Fatal(err)
	}

	job, _ = h.attended(o, anna, ben, dm, notify.SourceDirect)
	if _, err := h.Parts.Preferences.SetDND(ctx, h.Now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	h.Now = job.At
	if err := h.service.Delayed(t.Context(), job.Payload); err != nil || len(o.Pushed()) != 0 {
		t.Errorf("a push during do not disturb went: %v", err)
	}
	for _, reason := range []string{"muted", "dnd"} {
		if !strings.Contains(h.Logs.String(), `msg="push dropped" reason=`+reason) {
			t.Errorf("no drop logged for %s: %s", reason, h.Logs)
		}
	}
	if !strings.Contains(h.Logs.String(), `msg="push waits" reason=attending`) {
		t.Errorf("the wait is not logged as such: %s", h.Logs)
	}
}

// A message at the level all that waited goes only while the person still
// gets every message of the conversation: muted meanwhile, it does not.
func TestADelayedLevelAllPushHonoursMuteTurnedOnMeanwhile(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	ctx, anna, _ := h.pushPerson(o, "en")
	_, ben := h.Person()
	general := h.Channel(anna, ben)
	h.Update(ctx, preferences.SettingsChange{Level: notify.LevelAll, Keywords: []string{}, TimeZone: "UTC"})
	o.AtScreen = []uuid.UUID{anna}
	h.posted(o, general, uuid.NewV7(), ben)
	o.AtScreen = nil
	later := o.Scheduled()
	if len(later) != 1 {
		t.Fatalf("scheduled %+v", later)
	}
	if _, err := h.Parts.Preferences.SetChannel(ctx, notify.ChannelSettings{ChannelID: general, Muted: true}); err != nil {
		t.Fatal(err)
	}
	h.Now = later[0].At
	if err := h.service.Delayed(t.Context(), later[0].Payload); err != nil || len(o.Pushed()) != 0 {
		t.Errorf("a muted message at the level all went: %v", err)
	}
	if !strings.Contains(h.Logs.String(), "reason=\"not all\"") {
		t.Errorf("no drop logged: %s", h.Logs)
	}
}

// A person sends a few test pushes a minute; more are refused.
func TestTestPushesAreLimited(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	ctx, _, _ := h.pushPerson(o, "en")
	o.Allowance = 1
	if _, err := h.service.SendTest(ctx); err != nil {
		t.Fatal(err)
	}
	o.Pushed()
	if _, err := h.service.SendTest(ctx); !errors.Is(err, delivery.ErrRateLimited) || len(o.Pushed()) != 0 {
		t.Errorf("a test push over the limit: %v", err)
	}
}

// A direct message that came during do not disturb stays held when its
// push delay ends after do not disturb did, as its notification did
// when it kept one.
func TestADelayedPushThatCameDuringDoNotDisturbStaysHeld(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	ctx, anna, _ := h.pushPerson(o, "en")
	_, ben := h.Person()
	job, _ := h.attended(o, anna, ben, h.Channel(anna, ben), notify.SourceDirect)
	if _, err := h.Parts.Preferences.SetDND(ctx, h.Now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	h.Now = job.At
	if err := h.service.Delayed(t.Context(), job.Payload); err != nil || len(o.Pushed()) != 0 {
		t.Errorf("a push that came during do not disturb went after it: %v", err)
	}
}
