// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package push_test

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/deliverytest"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/push"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
)

// pushPerson is a person with push on and one browser subscribed.
func (h *harness) pushPerson(o *deliverytest.Outside, language string) (context.Context, uuid.UUID, string) {
	h.t.Helper()
	ctx, id := h.Person()
	o.Contacts[id] = delivery.Contact{Email: id.String() + "@example.org", Language: language, Role: identity.RoleMember}
	endpoint := "https://push.example.org/" + id.String()
	if _, err := h.service.Subscribe(ctx, browser(h.t, endpoint)); err != nil {
		h.t.Fatal(err)
	}
	if err := h.service.SetPush(ctx, true); err != nil {
		h.t.Fatal(err)
	}
	return ctx, id, endpoint
}

func browser(t *testing.T, endpoint string) push.SubscriptionInput {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	_, _ = rand.Read(auth)
	return push.SubscriptionInput{
		Endpoint: endpoint, P256dh: base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()), Auth: base64.URLEncoding.EncodeToString(auth),
	}
}

// A reply's push names its thread, so the browser closes it when the
// thread is read there and not when only the main view is.
func TestAReplysPushNamesItsThread(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	_, anna, _ := h.pushPerson(o, "en")
	_, ben := h.Person()
	dm := h.Channel(anna, ben)
	root := uuid.NewV7()
	r := h.Message(dm, ben, notify.Recipient{UserID: anna, Source: notify.SourceDirect})
	r.ThreadRootID = root
	h.Deliver(r)
	h.SendPushes()
	pushed := o.Pushed()
	if len(pushed) != 1 {
		t.Fatalf("pushed %+v", pushed)
	}
	want := fmt.Sprintf(`"tag":"%s","thread":"%s","id":`, dm, root)
	if !strings.Contains(pushed[0].Payload, want) {
		t.Errorf("payload %s\nwant it to hold %s", pushed[0].Payload, want)
	}
}

func TestADirectMessagePushesToAClosedTabWithoutItsText(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	_, anna, endpoint := h.pushPerson(o, "de")
	_, ben := h.Person()
	dm := h.Channel(anna, ben)
	o.Names[dm] = "Ben Berger"
	o.Accounts[ben] = delivery.Actor{Name: "Ben Berger", Kind: identity.KindPerson}
	r := h.Message(dm, ben, notify.Recipient{UserID: anna, Source: notify.SourceDirect})
	h.Conversations.Texts[r.MessageID] = "the secret plan"
	h.Deliver(r)
	h.SendPushes()
	pushed := o.Pushed()
	if len(pushed) != 1 || pushed[0].Endpoint != endpoint {
		t.Fatalf("pushed %+v", pushed)
	}
	want := fmt.Sprintf(`{"title":"Ben Berger","body":"Direktnachricht","url":"/messages/%s","tag":"%s","id":"%s","open":0}`,
		r.MessageID, dm, told(t, pushed[0]).ID)
	if pushed[0].Payload != want || strings.Contains(pushed[0].Payload, "secret") {
		t.Errorf("payload %s\nwant %s", pushed[0].Payload, want)
	}
}

// An urgent message's notification says so in its title, also for a
// thread reply that alone would not be urgent.
func TestAnUrgentMessageSaysSo(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	_, anna, _ := h.pushPerson(o, "en")
	_, ben := h.Person()
	dm := h.Channel(anna, ben)
	r := h.Message(dm, ben, notify.Recipient{UserID: anna, Source: notify.SourceThreadReply})
	r.Priority = notify.PriorityUrgent
	h.Deliver(r)
	h.SendPushes()
	pushed := o.Pushed()
	if len(pushed) != 1 || !strings.HasPrefix(pushed[0].Payload, `{"title":"Urgent · Aiyori"`) {
		t.Errorf("pushed %+v, want one push titled urgent", pushed)
	}
}

// A push's title names who sent it, as the recipient sees them, after an
// urgent message's priority; its line keeps the place and the reason. In
// a direct conversation of two the line names them no second time. The
// device shows the app's name already, so the title never repeats it while
// someone sent the message.
func TestAPushNamesItsSender(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	annaCtx, anna, _ := h.pushPerson(o, "es")
	_, ben := h.Person()
	general, dm := h.Channel(anna, ben), h.Channel(anna, ben)
	o.Names[general], o.Names[dm] = "#general", "Ben Berger"
	o.Accounts[ben] = delivery.Actor{Name: "Ben Berger", Kind: identity.KindPerson}

	urgent := h.Message(general, ben, notify.Recipient{UserID: anna, Source: notify.SourceMention})
	urgent.Priority = notify.PriorityUrgent
	h.Deliver(urgent)
	h.Deliver(h.Message(dm, ben, notify.Recipient{UserID: anna, Source: notify.SourceMention}))
	h.SendPushes()
	h.Update(annaCtx, preferences.SettingsChange{Level: notify.LevelAll, Keywords: []string{}, TimeZone: "UTC"})
	h.posted(o, general, uuid.NewV7(), ben)

	pushed := o.Pushed()
	want := []string{
		`{"title":"Urgente · Ben Berger","body":"Le han mencionado en #general"`,
		`{"title":"Ben Berger","body":"Le han mencionado en un mensaje directo"`,
		`{"title":"Ben Berger","body":"Nuevo mensaje en #general"`,
	}
	if len(pushed) != len(want) {
		t.Fatalf("pushed %+v", pushed)
	}
	for i, p := range pushed {
		if !strings.HasPrefix(p.Payload, want[i]) {
			t.Errorf("push %d: %s\nwant %s…", i, p.Payload, want[i])
		}
	}
}

// A direct message keeps its place where the place is not the sender
// alone: in a group conversation, and for an assistant answering in a
// direct conversation of people.
func TestADirectMessageKeepsItsPlaceUnlessItIsTheSender(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	_, anna, _ := h.pushPerson(o, "en")
	_, ben := h.Person()
	_, carl := h.Person()
	helper := uuid.NewV7()
	group, dm := h.Channel(anna, ben, carl), h.Channel(anna, ben, helper)
	o.Names[group], o.Names[dm] = "Ben Berger, Carl Castro", "Ben Berger"
	o.Accounts[ben] = delivery.Actor{Name: "Ben Berger", Kind: identity.KindPerson}
	o.Accounts[helper] = delivery.Actor{Name: "Helper", Kind: identity.KindAssistant}
	h.Deliver(h.Message(group, ben, notify.Recipient{UserID: anna, Source: notify.SourceDirect}))
	h.Deliver(h.Message(dm, helper, notify.Recipient{UserID: anna, Source: notify.SourceDirect}))
	h.SendPushes()
	pushed := o.Pushed()
	want := []string{
		`{"title":"Ben Berger","body":"New message in Ben Berger, Carl Castro"`,
		`{"title":"Helper","body":"New message in Ben Berger"`,
	}
	if len(pushed) != len(want) {
		t.Fatalf("pushed %+v", pushed)
	}
	for i, p := range pushed {
		if !strings.HasPrefix(p.Payload, want[i]) {
			t.Errorf("push %d: %s\nwant %s…", i, p.Payload, want[i])
		}
	}
}

// A sender the recipient may not see, as an erased account, is named by
// nobody: the title is the app's, as for a notice nobody sent, and a
// direct conversation with only them has no name either.
func TestAPushFromAnErasedSenderNamesTheApp(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	_, anna, _ := h.pushPerson(o, "en")
	_, dora := h.Person()
	general, dm := h.Channel(anna, dora), h.Channel(anna, dora)
	o.Names[general] = "#general"
	h.Deliver(h.Message(general, dora, notify.Recipient{UserID: anna, Source: notify.SourceMention}))
	h.Deliver(h.Message(dm, dora, notify.Recipient{UserID: anna, Source: notify.SourceDirect}))
	h.SendPushes()
	pushed := o.Pushed()
	want := []string{
		`{"title":"Aiyori","body":"You were mentioned in #general"`,
		`{"title":"Aiyori","body":"New message in a conversation"`,
	}
	if len(pushed) != len(want) {
		t.Fatalf("pushed %+v", pushed)
	}
	for i, p := range pushed {
		if !strings.HasPrefix(p.Payload, want[i]) {
			t.Errorf("push %d: %s\nwant %s…", i, p.Payload, want[i])
		}
	}
}

// A display name is chosen by its account, so one that reads as the app,
// the workspace or a priority in any language is marked with the
// account's kind; only the message's own priority puts one in front.
func TestASenderCannotPassForTheAppOrAPriority(t *testing.T) {
	for _, c := range []struct {
		name, language string
		kind           identity.Kind
		priority       notify.Priority
		title          string
	}{
		{"Aiyori", "en", identity.KindPerson, "", "Aiyori (person)"},
		{" aiyori ", "de", identity.KindAssistant, "", " aiyori  (Assistent)"},
		{"Acme Corp", "es", identity.KindService, "", "Acme Corp (cuenta de servicio)"},
		{"Urgent · Aiyori", "en", identity.KindPerson, "", "Urgent · Aiyori (person)"},
		{"Dringend·Chef", "en", identity.KindPerson, "", "Dringend·Chef (person)"},
		{"Re: IMPORTANTE · pago", "es", identity.KindPerson, "", "Re: IMPORTANTE · pago (persona)"},
		{"Wichtig · Aiyori", "de", identity.KindService, notify.PriorityUrgent, "Dringend · Wichtig · Aiyori (Dienstkonto)"},
		{"Anna Muster", "en", identity.KindPerson, notify.PriorityImportant, "Important · Anna Muster"},
		{"Urgent care team", "en", identity.KindPerson, "", "Urgent care team"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			o := h.Outside()
			o.Workspace.Name = "Acme Corp"
			_, anna, _ := h.pushPerson(o, c.language)
			sender := uuid.NewV7()
			general := h.Channel(anna, sender)
			o.Names[general] = "#general"
			o.Accounts[sender] = delivery.Actor{Name: c.name, Kind: c.kind}
			r := h.Message(general, sender, notify.Recipient{UserID: anna, Source: notify.SourceMention})
			r.Priority = c.priority
			h.Deliver(r)
			h.SendPushes()
			pushed := o.Pushed()
			want := `{"title":"` + c.title + `"`
			if len(pushed) != 1 || !strings.HasPrefix(pushed[0].Payload, want) {
				t.Errorf("pushed %+v, want the title %q", pushed, c.title)
			}
		})
	}
}

// Attending holds back only the push of the moment, which waits for the
// person's push delay; mute and do not disturb hold back any. Each drop is
// logged with its reason.
func TestNoPushNowWhileAttendingInDoNotDisturbOrMuted(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	ctx, anna, _ := h.pushPerson(o, "en")
	_, ben := h.Person()
	dm := h.Channel(anna, ben)
	direct := notify.Recipient{UserID: anna, Source: notify.SourceDirect}

	o.AtScreen = []uuid.UUID{anna}
	h.Deliver(h.Message(dm, ben, direct))
	h.SendPushes()
	o.AtScreen = nil
	if _, err := h.Parts.Preferences.SetChannel(ctx, notify.ChannelSettings{ChannelID: dm, Muted: true}); err != nil {
		t.Fatal(err)
	}
	h.Deliver(h.Message(dm, ben, direct))
	h.SendPushes()
	if _, err := h.Parts.Preferences.SetChannel(ctx, notify.ChannelSettings{ChannelID: dm}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Parts.Preferences.SetDND(ctx, h.Now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	h.Deliver(h.Message(dm, ben, direct))
	h.SendPushes()
	if pushed := o.Pushed(); len(pushed) != 0 {
		t.Errorf("pushed %+v", pushed)
	}
	if later := o.Scheduled(); len(later) != 1 {
		t.Errorf("scheduled %d pushes, want the attended one", len(later))
	}
	for _, reason := range []string{"attending", "muted", "dnd"} {
		if !strings.Contains(h.Logs.String(), "reason="+reason) {
			t.Errorf("no drop logged for %s: %s", reason, h.Logs)
		}
	}
}

func TestPushOffSendsNothingAndKeepsTheBrowsers(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	ctx, anna, _ := h.pushPerson(o, "en")
	_, ben := h.Person()
	err := h.service.SetPush(ctx, false)
	if subs, _ := h.service.Subscriptions(ctx); err != nil || h.View(ctx).Push || len(subs) != 1 {
		t.Fatalf("push off: %+v, %v", h.View(ctx), err)
	}
	h.Deliver(h.Message(h.Channel(anna, ben), ben, notify.Recipient{UserID: anna, Source: notify.SourceDirect}))
	h.SendPushes()
	if pushed := o.Pushed(); len(pushed) != 0 {
		t.Errorf("pushed %+v", pushed)
	}
}

func TestLevelAllPushesEveryMessageOnceAndNeverToItsAuthor(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	annaCtx, anna, _ := h.pushPerson(o, "en")
	_, ben, _ := h.pushPerson(o, "en")
	carlCtx, carl, _ := h.pushPerson(o, "en")
	general := h.Channel(anna, ben, carl)
	o.Names[general] = "#general"
	h.Update(annaCtx, preferences.SettingsChange{Level: notify.LevelAll, Keywords: []string{}, TimeZone: "UTC"})
	h.Update(carlCtx, preferences.SettingsChange{Level: notify.LevelAll, Keywords: []string{}, TimeZone: "UTC"})
	if _, err := h.Parts.Preferences.SetChannel(carlCtx, notify.ChannelSettings{ChannelID: general, Muted: true}); err != nil {
		t.Fatal(err)
	}
	r := h.Message(general, ben, notify.Recipient{UserID: anna, Source: notify.SourceMention})
	h.posted(o, general, r.MessageID, ben)
	h.Deliver(r)
	h.SendPushes()
	pushed := o.Pushed()
	if len(pushed) != 1 || !strings.Contains(pushed[0].Payload, `"body":"New message in #general"`) {
		t.Fatalf("pushed %+v", pushed)
	}
	for _, p := range pushed {
		if strings.HasSuffix(p.Endpoint, ben.String()) || strings.HasSuffix(p.Endpoint, carl.String()) {
			t.Errorf("pushed to the author or a muted member: %s", p.Endpoint)
		}
	}
}

func TestAStalePushIsDroppedAndAGoneBrowserForgotten(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	ctx, anna, endpoint := h.pushPerson(o, "en")
	_, ben := h.Person()
	dm := h.Channel(anna, ben)
	h.Deliver(h.Message(dm, ben, notify.Recipient{UserID: anna, Source: notify.SourceDirect}))
	h.Now = h.Now.Add(time.Hour)
	h.SendPushes()
	if pushed := o.Pushed(); len(pushed) != 0 {
		t.Errorf("an old push went: %+v", pushed)
	}
	o.Gone[endpoint] = true
	h.Deliver(h.Message(dm, ben, notify.Recipient{UserID: anna, Source: notify.SourceDirect}))
	h.Choices.Events()
	h.SendPushes()
	if subs, _ := h.service.Subscriptions(ctx); len(subs) != 0 {
		t.Errorf("a gone subscription stayed: %+v", subs)
	}
	// Anna's tabs hear of it and stop leaving their alerts to push.
	if events := h.Choices.Events(); len(events) != 1 || events[0] != delivery.SettingsChanged(anna) {
		t.Errorf("events %+v, want anna's settings changed", events)
	}
}

func TestSubscriptionsAreCheckedRenewedAndBounded(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	ctx, _, endpoint := h.pushPerson(o, "en")
	bad := browser(t, endpoint)
	for _, in := range []push.SubscriptionInput{
		{Endpoint: "http://push.example.org/x", P256dh: bad.P256dh, Auth: bad.Auth},
		{Endpoint: endpoint, P256dh: "AAAA", Auth: bad.Auth},
		{Endpoint: endpoint, P256dh: bad.P256dh, Auth: "AAAA"},
	} {
		if _, err := h.service.Subscribe(ctx, in); !errors.Is(err, delivery.ErrInvalidInput) {
			t.Errorf("%+v: %v", in, err)
		}
	}
	first, _ := h.service.Subscriptions(ctx)
	h.Now = h.Now.Add(time.Minute)
	again, err := h.service.Subscribe(ctx, browser(t, endpoint))
	if err != nil || again.ID != first[0].ID || !again.RenewedAt.Equal(h.Now) {
		t.Errorf("renewal: %+v, %v", again, err)
	}
	for i := range 12 {
		h.Now = h.Now.Add(time.Minute)
		if _, err := h.service.Subscribe(ctx, browser(t, fmt.Sprintf("https://push.example.org/%d", i))); err != nil {
			t.Fatal(err)
		}
	}
	subs, _ := h.service.Subscriptions(ctx)
	if len(subs) != 10 || subs[0].Endpoint != "https://push.example.org/11" {
		t.Errorf("%d subscriptions, newest %s", len(subs), subs[0].Endpoint)
	}
	other, _ := h.Person()
	if err := h.service.Unsubscribe(other, subs[0].ID); !errors.Is(err, delivery.ErrNotFound) {
		t.Errorf("someone else removed it: %v", err)
	}
	if err := h.service.Unsubscribe(ctx, subs[0].ID); err != nil {
		t.Error(err)
	}
	h.Now = h.Now.Add(delivery.SubscriptionRetention + time.Hour)
	if _, _, err := h.service.Prune(t.Context()); err != nil {
		t.Fatal(err)
	}
	if subs, _ := h.service.Subscriptions(ctx); len(subs) != 0 {
		t.Errorf("subscriptions outlived retention: %d", len(subs))
	}
}

func TestWithoutAVAPIDKeyPushCannotBeTurnedOn(t *testing.T) {
	h := newHarness(t)
	ctx, _ := h.Person()
	if err := h.service.SetPush(ctx, true); !errors.Is(err, delivery.ErrConflict) {
		t.Errorf("turned on: %v", err)
	}
	if _, err := h.service.Subscribe(ctx, browser(t, "https://push.example.org/x")); !errors.Is(err, delivery.ErrConflict) {
		t.Errorf("subscribed: %v", err)
	}
	o, err := h.service.Options(ctx)
	if err != nil || o.Push || o.Mail || o.PublicKey != "" {
		t.Errorf("options %+v, %v", o, err)
	}
}

func TestErasureTakesTheBrowsersAndTheChoice(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	ctx, me, _ := h.pushPerson(o, "en")
	if err := h.service.Erase(t.Context(), me); err != nil {
		t.Fatal(err)
	}
	if subs, err := h.service.Subscriptions(ctx); err != nil || h.View(ctx).Push || len(subs) != 0 {
		t.Errorf("left after erasure: %+v, %v", subs, err)
	}
}

func TestAnEndpointIsOnPort443AndStoredWithoutIt(t *testing.T) {
	h := newHarness(t)
	h.Outside()
	ctx, _ := h.Person()
	for _, endpoint := range []string{"https://push.example.org:8443/x", "https://127.0.0.1:22/x", "https://push.example.org:0/x"} {
		if _, err := h.service.Subscribe(ctx, browser(t, endpoint)); !errors.Is(err, delivery.ErrInvalidInput) {
			t.Errorf("%s: %v", endpoint, err)
		}
	}
	sub, err := h.service.Subscribe(ctx, browser(t, "https://push.example.org:443/x"))
	if err != nil || sub.Endpoint != "https://push.example.org/x" {
		t.Fatalf("stored %q, %v", sub.Endpoint, err)
	}
	again, err := h.service.Subscribe(ctx, browser(t, "https://push.example.org/x"))
	if err != nil || again.ID != sub.ID {
		t.Errorf("the same endpoint without the port is another subscription: %+v, %v", again, err)
	}
}

func TestNoPushToWhoLeftTheConversationWhileItWaited(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	_, anna, _ := h.pushPerson(o, "en")
	_, ben := h.Person()
	dm := h.Channel(anna, ben)
	h.Deliver(h.Message(dm, ben, notify.Recipient{UserID: anna, Source: notify.SourceDirect}))
	h.Conversations.MembersOf[dm] = []uuid.UUID{ben}
	h.SendPushes()
	if pushed := o.Pushed(); len(pushed) != 0 {
		t.Errorf("pushed to a former member: %+v", pushed)
	}
}

// posted runs the module's job of a message chat posted now.
func (h *harness) posted(o *deliverytest.Outside, channelID, messageID, authorID uuid.UUID) {
	h.t.Helper()
	o.PostedTimes[messageID], o.Authors[messageID] = h.Now, authorID
	payload := fmt.Sprintf(`{"type":"message.posted","channelId":"%s","messageId":"%s","userId":"%s"}`, channelID, messageID, authorID)
	if err := h.service.MessagePosted(h.t.Context(), []byte(payload)); err != nil {
		h.t.Fatal(err)
	}
}

// The relay hands a job at least once: one that runs again pushes
// nothing more, and a message whose job waited too long pushes nothing.
func TestAJobThatRunsTwiceOrLatePushesOnce(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	annaCtx, anna, _ := h.pushPerson(o, "en")
	_, ben := h.Person()
	general := h.Channel(anna, ben)
	h.Update(annaCtx, preferences.SettingsChange{Level: notify.LevelAll, Keywords: []string{}, TimeZone: "UTC"})
	dm := h.Channel(anna, ben)
	h.Deliver(h.Message(dm, ben, notify.Recipient{UserID: anna, Source: notify.SourceDirect}))
	again := slices.Clone(h.Pending)
	h.SendPushes()
	h.Pending = again
	h.SendPushes()
	message := uuid.NewV7()
	h.posted(o, general, message, ben)
	h.posted(o, general, message, ben)
	if pushed := o.Pushed(); len(pushed) != 2 {
		t.Errorf("pushed %d times, want once per message: %+v", len(pushed), pushed)
	}
	late := uuid.NewV7()
	o.PostedTimes[late] = h.Now.Add(-time.Hour)
	payload := fmt.Sprintf(`{"type":"message.posted","channelId":"%s","messageId":"%s","userId":"%s"}`, general, late, ben)
	if err := h.service.MessagePosted(t.Context(), []byte(payload)); err != nil {
		t.Fatal(err)
	}
	if pushed := o.Pushed(); len(pushed) != 0 {
		t.Errorf("a message of an hour ago pushed: %+v", pushed)
	}
}

// A push no push service took goes with the job's next attempt; once one
// browser got it, no attempt sends it again.
func TestAPushNoServiceTookGoesAgain(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	annaCtx, anna, endpoint := h.pushPerson(o, "en")
	_, ben := h.Person()
	h.Deliver(h.Message(h.Channel(anna, ben), ben, notify.Recipient{UserID: anna, Source: notify.SourceDirect}))
	payload, err := h.Pending[0].Payload()
	if err != nil {
		t.Fatal(err)
	}
	o.Failing[endpoint] = true
	if err := h.Hear(t.Context(), notify.MessageAlerted, payload); err == nil {
		t.Fatal("the failure did not fail the job")
	}
	other := "https://push.example.org/other"
	if _, err := h.service.Subscribe(annaCtx, browser(t, other)); err != nil {
		t.Fatal(err)
	}
	// The second attempt reaches the other browser alone, which is enough.
	if err := h.Hear(t.Context(), notify.MessageAlerted, payload); err == nil {
		t.Fatal("the browser that failed was not reported")
	}
	o.Failing[endpoint] = false
	if err := h.Hear(t.Context(), notify.MessageAlerted, payload); err != nil {
		t.Fatal(err)
	}
	if pushed := o.Pushed(); len(pushed) != 1 || pushed[0].Endpoint != other {
		t.Errorf("pushed %+v, want the other browser once", pushed)
	}
}

// The push level is the person's apart from the desktop's: all pushes
// every message where the desktop alerts for mentions only, and nothing
// pushes no mention where the desktop alerts for it.
func TestThePushLevelDecidesApartFromTheDesktop(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	annaCtx, anna, _ := h.pushPerson(o, "en")
	_, ben, _ := h.pushPerson(o, "en")
	carlCtx, carl, _ := h.pushPerson(o, "en")
	general := h.Channel(anna, ben, carl)
	o.Names[general] = "#general"
	h.Update(annaCtx, preferences.SettingsChange{Level: notify.LevelMentions, PushLevel: notify.LevelAll, Keywords: []string{}, TimeZone: "UTC"})
	h.Update(carlCtx, preferences.SettingsChange{Level: notify.LevelMentions, PushLevel: notify.LevelNothing, Keywords: []string{}, TimeZone: "UTC"})
	r := h.Message(general, ben, notify.Recipient{UserID: carl, Source: notify.SourceMention})
	h.posted(o, general, r.MessageID, ben)
	h.Deliver(r)
	h.SendPushes()
	pushed := o.Pushed()
	if len(pushed) != 1 || !strings.HasSuffix(pushed[0].Endpoint, anna.String()) {
		t.Fatalf("pushed %+v, want anna's message alone", pushed)
	}
}

// A mention the desktop level of nothing silences still pushes at a push
// level of mentions, but not during do not disturb.
func TestAPushLevelPushesNoMentionDuringDoNotDisturb(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	ctx, anna, _ := h.pushPerson(o, "en")
	_, ben := h.Person()
	general := h.Channel(anna, ben)
	o.Names[general] = "#general"
	h.Update(ctx, preferences.SettingsChange{Level: notify.LevelNothing, PushLevel: notify.LevelMentions, Keywords: []string{}, TimeZone: "UTC"})
	mention := notify.Recipient{UserID: anna, Source: notify.SourceMention}
	if _, err := h.Parts.Preferences.SetDND(ctx, h.Now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	h.Deliver(h.Message(general, ben, mention))
	h.SendPushes()
	if pushed := o.Pushed(); len(pushed) != 0 {
		t.Fatalf("pushed during do not disturb: %+v", pushed)
	}
	if _, err := h.Parts.Preferences.EndDND(ctx); err != nil {
		t.Fatal(err)
	}
	h.Deliver(h.Message(general, ben, mention))
	h.SendPushes()
	if pushed := o.Pushed(); len(pushed) != 1 {
		t.Errorf("pushed %+v after do not disturb, want the mention", pushed)
	}
}

// An assistant's answer is posted empty when it opens and closes 20
// minutes later: its push is dated from when it closed (chat's Posted,
// which the fake answers with the time of its request), so it goes.
func TestAnAnswerThatClosesLatePushes(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	_, anna, _ := h.pushPerson(o, "en")
	bot := uuid.NewV7()
	dm := h.Channel(anna, bot)
	answer := h.Message(dm, bot, notify.Recipient{UserID: anna, Source: notify.SourceDirect})
	h.posted(o, dm, answer.MessageID, bot)
	h.Now = h.Now.Add(20 * time.Minute)
	h.Deliver(answer)
	h.SendPushes()
	if pushed := o.Pushed(); len(pushed) != 1 {
		t.Errorf("pushed %+v, want the answer that closed now", pushed)
	}
}

// A producer's source pushes its producer's line in the person's language,
// naming the channel, as a linked group's change of a membership: it is no
// message, so it never reads as one.
func TestAProducersSourcePushesItsLine(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	_, anna, _ := h.pushPerson(o, "de")
	_, ben := h.Person()
	c := h.Channel(anna, ben)
	o.Names[c] = "Dev"
	r := notify.NewRequest()
	r.ChannelID, r.Subject = c, notify.Subject{Kind: "group", ID: uuid.NewV7()}
	r.Line = notify.Line{"en": "A group added you to {place}", "de": "Eine Gruppe hat Sie zu {place} hinzugefügt"}
	r.Recipients = []notify.Recipient{{UserID: anna, Source: "groupJoined"}}
	h.Deliver(r)
	h.SendPushes()
	pushed := o.Pushed()
	if len(pushed) != 1 || !strings.Contains(pushed[0].Payload, `"body":"Eine Gruppe hat Sie zu Dev hinzugefügt"`) {
		t.Errorf("pushed %+v, want one push in German that a group added Anna to Dev", pushed)
	}
}

// A push about no message or conversation opens the page its producer
// names, as a due reminder of a text opens the reminders; without one,
// the inbox.
func TestAPushAboutNoConversationOpensItsProducersPage(t *testing.T) {
	h := newHarness(t)
	o := h.Outside()
	_, anna, _ := h.pushPerson(o, "en")
	for link, want := range map[string]string{"/reminders": "/reminders", "": "/"} {
		r := notify.NewRequest()
		r.Line, r.Link = notify.Line{"en": "A reminder is due"}, link
		r.Recipients = []notify.Recipient{{UserID: anna, Source: "reminder"}}
		h.Deliver(r)
		h.SendPushes()
		pushed := o.Pushed()
		if len(pushed) == 0 || !strings.Contains(pushed[len(pushed)-1].Payload, `"url":"`+want+`"`) {
			t.Errorf("link %q: pushed %+v, want one opening %s", link, pushed, want)
		}
	}
}
