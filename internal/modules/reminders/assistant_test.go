// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reminders_test

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders/reminderstest"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

func TestAnAssistantRemindsThePersonWhoAskedOnly(t *testing.T) {
	h := reminderstest.NewHarness(t)
	ada, adaID := h.Person()
	bob, bobID := h.Person()
	bot, botID := h.Assistant(uuid.UUID{})
	general := h.Channel(ada, "general")
	h.Join(ada, general.ID, botID, bobID)
	asked := h.Post(ada, general.ID, "remind me tomorrow")

	review := reminders.NewReminder{MessageID: asked.ID, Text: "review the release notes", RemindAt: h.Now.Add(24 * time.Hour)}
	r, err := h.Service.RemindFor(bot, adaID, uuid.UUID{}, review)
	if err != nil {
		t.Fatalf("remind for: %v", err)
	}
	if r.UserID != adaID || r.SetBy != botID {
		t.Fatalf("reminder = %+v, want Ada's set by the assistant", r)
	}
	if page, _ := h.Service.Reminders(bob, reminders.ReminderQuery{Limit: 10}); len(page.Items) != 0 {
		t.Fatalf("Bob sees %d reminders", len(page.Items))
	}
	_, err = h.Service.RemindFor(ada, bobID, uuid.UUID{}, reminders.NewReminder{Text: "x", RemindAt: h.Now.Add(time.Hour)})
	if !errors.Is(err, reminders.ErrForbidden) {
		t.Fatalf("a person reminds another: %v, want ErrForbidden", err)
	}
	h.Now = h.Now.Add(25 * time.Hour)
	h.Run()
	notices := h.Store.Notices()
	if len(notices) != 1 {
		t.Fatalf("notices = %d, want 1", len(notices))
	}
	req, ok := notices[0].(notify.Request)
	if !ok || len(req.Recipients) != 1 || req.Recipients[0].UserID != adaID {
		t.Fatalf("notice = %+v, want Ada alone", notices[0])
	}
	// She snoozes and deletes it like her own.
	if _, err := h.Service.UpdateReminder(ada, r.ID, reminders.ReminderChange{RemindAt: new(h.Now.Add(time.Hour))}); err != nil {
		t.Fatalf("snooze: %v", err)
	}
	if err := h.Service.CompleteReminder(ada, r.ID); err != nil {
		t.Fatalf("done: %v", err)
	}
}

// Another module reminds a person as the one who acted: the reminder is
// the person's, names who set it, needs a message they read, and drops.
func TestAModuleRemindsAPersonOfAMessageTheyRead(t *testing.T) {
	h := reminderstest.NewHarness(t)
	ada, adaID := h.Person()
	bob, bobID := h.Person()
	_, carolID := h.Person()
	general := h.Channel(ada, "general")
	h.Join(ada, general.ID, bobID)
	item := h.Post(ada, general.ID, "Bob ships the release")

	r, err := h.Service.RemindOf(ada, bobID, reminders.NewReminder{MessageID: item.ID, Text: "ship the release", RemindAt: h.Now.Add(time.Hour)})
	if err != nil || r.UserID != bobID || r.SetBy != adaID {
		t.Fatalf("remind of = %+v, %v; want Bob's set by Ada", r, err)
	}
	private, err := h.Parts.CreateChannel(ada, channels.NewChannel{Name: "private", Kind: chat.KindPrivate})
	if err != nil {
		t.Fatal(err)
	}
	secret := h.Post(ada, private.ID, "only Ada reads this")
	if _, err := h.Service.RemindOf(ada, carolID, reminders.NewReminder{MessageID: secret.ID, RemindAt: h.Now.Add(time.Hour)}); err == nil {
		t.Fatal("Carol was reminded of a message she may not read")
	}
	own, err := h.Service.RemindOf(bob, bobID, reminders.NewReminder{MessageID: item.ID, RemindAt: h.Now.Add(time.Hour)})
	if err != nil || own.SetBy != (uuid.UUID{}) {
		t.Fatalf("own reminder = %+v, %v; want no setter", own, err)
	}
	if err := h.Service.DropReminder(t.Context(), bobID, r.ID); err != nil {
		t.Fatalf("drop: %v", err)
	}
	if err := h.Service.DropReminder(t.Context(), bobID, r.ID); err != nil {
		t.Fatalf("drop twice: %v", err)
	}
	if page, _ := h.Service.Reminders(bob, reminders.ReminderQuery{Limit: 10}); len(page.Items) != 1 || page.Items[0].ID != own.ID {
		t.Fatalf("Bob keeps %+v, want his own only", page.Items)
	}
}

// Reminders of action items have their own bound: a person whose own
// reminders are full is still reminded of an item, and the items' bound
// holds by itself.
func TestRemindersOfItemsHaveTheirOwnBound(t *testing.T) {
	h := reminderstest.NewHarness(t)
	ada, adaID := h.Person()
	general := h.Channel(ada, "general")
	item := h.Post(ada, general.ID, "Ada ships it")
	at := h.Now.Add(time.Hour)
	for range reminders.MaxReminders {
		if _, err := h.Service.Remind(ada, reminders.NewReminder{Text: "mine", RemindAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.Service.Remind(ada, reminders.NewReminder{Text: "one more", RemindAt: at}); !errors.Is(err, reminders.ErrConflict) {
		t.Fatalf("past the own bound: %v", err)
	}
	for i := range reminders.MaxItemReminders {
		if r, err := h.Service.RemindOf(ada, adaID, reminders.NewReminder{MessageID: item.ID, RemindAt: at}); err != nil || !r.ForItem {
			t.Fatalf("item reminder %d = %+v, %v", i, r, err)
		}
	}
	if _, err := h.Service.RemindOf(ada, adaID, reminders.NewReminder{MessageID: item.ID, RemindAt: at}); !errors.Is(err, reminders.ErrConflict) {
		t.Fatalf("past the items' bound: %v", err)
	}
}

func TestAnAssistantsRemindersAreBounded(t *testing.T) {
	h := reminderstest.NewHarness(t)
	_, adaID := h.Person()
	bot, _ := h.Assistant(adaID)
	for range reminders.MaxReminders {
		if _, err := h.Service.RemindFor(bot, adaID, uuid.UUID{}, reminders.NewReminder{Text: "x", RemindAt: h.Now.Add(time.Hour)}); err != nil {
			t.Fatalf("remind: %v", err)
		}
	}
	_, err := h.Service.RemindFor(bot, adaID, uuid.UUID{}, reminders.NewReminder{Text: "x", RemindAt: h.Now.Add(time.Hour)})
	if !errors.Is(err, reminders.ErrConflict) {
		t.Fatalf("past the bound: %v, want ErrConflict", err)
	}
}

// A module that fixed a reminder's id sets it once, however often it
// asks: a retried job finds the reminder it set.
func TestAReminderOfAFixedIDIsSetOnce(t *testing.T) {
	h := reminderstest.NewHarness(t)
	ada, _ := h.Person()
	bob, bobID := h.Person()
	in := reminders.NewReminder{ID: uuid.NewV7(), Text: "send the agenda", RemindAt: h.Now.Add(time.Hour)}
	first, err := h.Service.RemindOf(ada, bobID, in)
	if err != nil || first.ID != in.ID {
		t.Fatalf("first = %+v, %v; want the fixed id", first, err)
	}
	in.Text = "again"
	again, err := h.Service.RemindOf(ada, bobID, in)
	if err != nil || again.ID != in.ID || again.Text != "send the agenda" {
		t.Errorf("again = %+v, %v; want the first reminder", again, err)
	}
	page, err := h.Service.Reminders(bob, reminders.ReminderQuery{Limit: 10})
	if err != nil || len(page.Items) != 1 {
		t.Errorf("Bob's reminders %+v, %v; want one", page.Items, err)
	}
}
