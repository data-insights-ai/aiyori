// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reminders_test

import (
	"errors"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders/reminderstest"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

func TestAReminderFallsDueOnceAndIsSnoozedOrDone(t *testing.T) {
	h := reminderstest.NewHarness(t)
	ada, adaID := h.Person()
	c := h.Channel(ada, "general")
	m := h.Post(ada, c.ID, "read this")
	r, err := h.Service.Remind(ada, reminders.NewReminder{MessageID: m.ID, RemindAt: h.Now.Add(20 * time.Minute)})
	if err != nil || r.ChannelID != c.ID || r.Due() {
		t.Fatalf("remind: %+v, %v", r, err)
	}
	h.Now = h.Now.Add(20 * time.Minute)
	if n := h.Run(); n != 1 {
		t.Fatalf("handled %d", n)
	}
	if n := h.Run(); n != 0 {
		t.Errorf("due twice: %d", n)
	}
	due := h.EventsOf(reminders.ReminderDue)
	if len(due) != 1 || due[0].ReminderID != r.ID || due[0].Topic() != chat.UserTopic(adaID) {
		t.Fatalf("due events: %+v", due)
	}
	got, _ := h.Service.Reminder(ada, r.ID)
	if !got.Due() {
		t.Errorf("not due: %+v", got)
	}
	later := h.Now.Add(time.Hour)
	snoozed, err := h.Service.UpdateReminder(ada, r.ID, reminders.ReminderChange{RemindAt: &later})
	if err != nil || snoozed.Due() {
		t.Fatalf("snooze: %+v, %v", snoozed, err)
	}
	h.Now = later
	if h.Run(); len(h.EventsOf(reminders.ReminderDue)) != 2 {
		t.Error("a snoozed reminder falls due again")
	}
	if err := h.Service.CompleteReminder(ada, r.ID); err != nil {
		t.Fatal(err)
	}
	// Each time it falls due notify is asked to tell Ada, about the message,
	// under an id of its own for that time; snoozing and finishing it mark
	// read what it notified, with ids only.
	asked := h.Store.Notices()
	if len(asked) != 4 {
		t.Fatalf("notify asked %d times: %+v", len(asked), asked)
	}
	first, _ := asked[0].(notify.Request)
	second, _ := asked[2].(notify.Request)
	if first.ChannelID != c.ID || first.MessageID != m.ID || len(first.Recipients) != 1 ||
		first.Recipients[0] != (notify.Recipient{UserID: adaID, Source: reminders.SourceReminder}) || second.ID == first.ID {
		t.Errorf("requests %+v", asked)
	}
	gone := func(r notify.Request) notify.Gone {
		return notify.Gone{UserID: adaID, RequestID: r.ID, ChannelID: c.ID}
	}
	if asked[1] != gone(first) || asked[3] != gone(second) || asked[1].Key() != first.Key() || asked[3].Key() != second.Key() {
		t.Errorf("settled %+v, %+v", asked[1], asked[3])
	}
	if page, _ := h.Service.Reminders(ada, reminders.ReminderQuery{}); len(page.Items) != 0 {
		t.Errorf("done stays: %+v", page.Items)
	}
}

func TestAReminderIsAboutAReadableMessageOrAText(t *testing.T) {
	h := reminderstest.NewHarness(t)
	ada, _ := h.Person()
	bob, _ := h.Person()
	secret, _ := h.Parts.CreateChannel(ada, channels.NewChannel{Name: "secret", Kind: chat.KindPrivate})
	m := h.Post(ada, secret.ID, "private")
	soon := h.Now.Add(time.Hour)
	if _, err := h.Service.Remind(bob, reminders.NewReminder{MessageID: m.ID, RemindAt: soon}); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("a message one may not read: %v", err)
	}
	for name, in := range map[string]reminders.NewReminder{
		"nothing":   {RemindAt: soon},
		"too long":  {Text: strings.Repeat("x", 1001), RemindAt: soon},
		"past time": {Text: "x", RemindAt: h.Now.Add(-time.Minute)},
	} {
		if _, err := h.Service.Remind(ada, in); !errors.Is(err, reminders.ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
	plain, err := h.Service.Remind(ada, reminders.NewReminder{Text: " call Bob ", RemindAt: soon})
	if err != nil || plain.Text != "call Bob" || plain.MessageID != (uuid.UUID{}) {
		t.Fatalf("plain: %+v, %v", plain, err)
	}
	if _, err := h.Service.UpdateReminder(ada, plain.ID, reminders.ReminderChange{Text: new("")}); !errors.Is(err, reminders.ErrInvalidInput) {
		t.Errorf("a plain reminder keeps a text: %v", err)
	}
	if err := h.Service.CompleteReminder(bob, plain.ID); !errors.Is(err, reminders.ErrNotFound) {
		t.Errorf("someone else's: %v", err)
	}
}

// A reminder of a message shows which message it is, so a key needs
// chat:read for one; a text reminder needs no more than schedule:write.
func TestAMessageReminderNeedsAKeyThatMayRead(t *testing.T) {
	h := reminderstest.NewHarness(t)
	ada, adaID := h.Person()
	c := h.Channel(ada, "general")
	m := h.Post(ada, c.ID, "look at this")
	key := h.Key(adaID, identity.ScopeScheduleWrite)
	soon := h.Now.Add(time.Hour)
	if _, err := h.Service.Remind(key, reminders.NewReminder{MessageID: m.ID, RemindAt: soon}); !errors.Is(err, reminders.ErrForbidden) {
		t.Errorf("without chat:read: %v", err)
	}
	if _, err := h.Service.Remind(key, reminders.NewReminder{Text: "call Bob", RemindAt: soon}); err != nil {
		t.Errorf("a text: %v", err)
	}
}
