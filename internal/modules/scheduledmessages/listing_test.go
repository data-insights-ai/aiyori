// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scheduledmessages_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages/scheduledmessagestest"
)

// reminderTexts pages through the caller's reminders q asks for, two at a
// time.
func reminderTexts(t *testing.T, h *scheduledmessagestest.Harness, ctx context.Context, q reminders.ReminderQuery) []string {
	t.Helper()
	var out []string
	q.Limit = 2
	for range 10 {
		page, err := h.Reminders.Reminders(ctx, q)
		if err != nil {
			t.Fatalf("reminders %+v: %v", q, err)
		}
		for _, r := range page.Items {
			out = append(out, r.Text)
		}
		if page.Next == "" {
			return out
		}
		q.Cursor = page.Next
	}
	t.Fatalf("more than 10 pages for %+v", q)
	return nil
}

// Reminders come by their time, due or waiting as asked, and a page goes
// on behind its last one even when that one was done meanwhile.
func TestRemindersPageByTimeAndDue(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	ada, _ := h.Person()
	for _, r := range []struct {
		text string
		in   time.Duration
	}{{"third", 3 * time.Hour}, {"first", time.Minute}, {"fourth", 4 * time.Hour}, {"second", 2 * time.Minute}} {
		if _, err := h.Reminders.Remind(ada, reminders.NewReminder{Text: r.text, RemindAt: h.Now.Add(r.in)}); err != nil {
			t.Fatal(err)
		}
	}
	if got := reminderTexts(t, h, ada, reminders.ReminderQuery{}); !slices.Equal(got, []string{"first", "second", "third", "fourth"}) {
		t.Errorf("by time: %v", got)
	}
	h.Now = h.Now.Add(time.Hour)
	h.Run()
	due, waiting := true, false
	if got := reminderTexts(t, h, ada, reminders.ReminderQuery{Due: &due}); !slices.Equal(got, []string{"first", "second"}) {
		t.Errorf("due: %v", got)
	}
	if got := reminderTexts(t, h, ada, reminders.ReminderQuery{Due: &waiting}); !slices.Equal(got, []string{"third", "fourth"}) {
		t.Errorf("waiting: %v", got)
	}
	first, _ := h.Reminders.Reminders(ada, reminders.ReminderQuery{Limit: 1})
	if err := h.Reminders.CompleteReminder(ada, first.Items[0].ID); err != nil {
		t.Fatal(err)
	}
	next, err := h.Reminders.Reminders(ada, reminders.ReminderQuery{Cursor: first.Next, Limit: 1})
	if err != nil || len(next.Items) != 1 || next.Items[0].Text != "second" {
		t.Errorf("behind a reminder done meanwhile: %+v, %v", next.Items, err)
	}
}

// Drafts come the last edited first; scheduled messages by when they go.
func TestDraftsAndScheduledMessagesPageInTheirOrder(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	ada, _ := h.Person()
	one, two := h.Channel(ada, "one"), h.Channel(ada, "two")
	for _, c := range []chat.ChannelView{one, two} {
		if _, _, err := h.Drafts.SaveDraft(ada, drafts.Place{ChannelID: c.ID}, "draft in "+c.Name); err != nil {
			t.Fatal(err)
		}
		h.Now = h.Now.Add(time.Minute)
	}
	drafted, _ := h.Drafts.Drafts(ada, "", 1)
	more, _ := h.Drafts.Drafts(ada, drafted.Next, 1)
	if len(drafted.Items) != 1 || drafted.Items[0].ChannelID != two.ID || len(more.Items) != 1 || more.Items[0].ChannelID != one.ID || more.Next != "" {
		t.Errorf("drafts: %+v then %+v", drafted, more)
	}
	later := h.Schedule(ada, one.ID, "later", 2*time.Hour)
	sooner := h.Schedule(ada, one.ID, "sooner", time.Hour)
	first, _ := h.Service.ScheduledMessages(ada, "", 1)
	second, _ := h.Service.ScheduledMessages(ada, first.Next, 1)
	if first.Items[0].ID != sooner.ID || second.Items[0].ID != later.ID || second.Next != "" {
		t.Errorf("scheduled: %+v then %+v", first, second)
	}
}

// A cursor holds to the list that gave it: one of another list (drafts,
// scheduled messages, reminders all, due or waiting) is refused rather
// than read as a place in this one.
func TestAListRefusesACursorItDidNotGive(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	ada, _ := h.Person()
	one, two := h.Channel(ada, "one"), h.Channel(ada, "two")
	for _, c := range []chat.ChannelView{one, two} {
		if _, _, err := h.Drafts.SaveDraft(ada, drafts.Place{ChannelID: c.ID}, "x"); err != nil {
			t.Fatal(err)
		}
		h.Schedule(ada, c.ID, "x", 3*time.Hour)
	}
	for _, in := range []time.Duration{time.Minute, 2 * time.Minute, 3 * time.Hour, 4 * time.Hour} {
		if _, err := h.Reminders.Remind(ada, reminders.NewReminder{Text: "x", RemindAt: h.Now.Add(in)}); err != nil {
			t.Fatal(err)
		}
	}
	h.Now = h.Now.Add(time.Hour)
	h.Run()
	due, waiting := true, false
	drafted, _ := h.Drafts.Drafts(ada, "", 1)
	messages, _ := h.Service.ScheduledMessages(ada, "", 1)
	all, _ := h.Reminders.Reminders(ada, reminders.ReminderQuery{Limit: 1})
	dueOnes, _ := h.Reminders.Reminders(ada, reminders.ReminderQuery{Due: &due, Limit: 1})
	lists := map[string]func(cursor string) error{
		drafted.Next:  func(c string) error { _, err := h.Drafts.Drafts(ada, c, 1); return err },
		messages.Next: func(c string) error { _, err := h.Service.ScheduledMessages(ada, c, 1); return err },
		all.Next: func(c string) error {
			_, err := h.Reminders.Reminders(ada, reminders.ReminderQuery{Cursor: c, Limit: 1})
			return err
		},
		dueOnes.Next: func(c string) error {
			_, err := h.Reminders.Reminders(ada, reminders.ReminderQuery{Due: &due, Cursor: c, Limit: 1})
			return err
		},
	}
	for own, list := range lists {
		if own == "" {
			t.Fatal("a list of two gave no cursor")
		}
		if err := list(own); err != nil {
			t.Errorf("its own cursor %q: %v", own, err)
		}
		for other := range lists {
			if other != own && !invalid(list(other)) {
				t.Errorf("cursor %q in the list of %q: want ErrInvalidInput", other, own)
			}
		}
	}
	if _, err := h.Reminders.Reminders(ada, reminders.ReminderQuery{Due: &waiting, Cursor: dueOnes.Next}); !invalid(err) {
		t.Errorf("a due cursor among the waiting: %v", err)
	}
}

// A cursor no list gave is refused.
func TestAListRefusesACursorNoListGave(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	ada, _ := h.Person()
	for _, cursor := range []string{"!!", chat.EncodeKey("x", "y"), chat.EncodeKey("drafts", "1", "x"), chat.EncodeKey("drafts", "1\x00", uuid.NewV7().String())} {
		if _, err := h.Drafts.Drafts(ada, cursor, 0); !invalid(err) {
			t.Errorf("cursor %q: %v, want ErrInvalidInput", cursor, err)
		}
	}
}

// The summary counts without listing, and a limited key counts only its
// channels.
func TestTheSummaryCountsWhatIsSetAside(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	ada, adaID := h.Person()
	mine, other := h.Channel(ada, "mine"), h.Channel(ada, "other")
	for _, c := range []chat.ChannelView{mine, other} {
		if _, _, err := h.Drafts.SaveDraft(ada, drafts.Place{ChannelID: c.ID}, "draft"); err != nil {
			t.Fatal(err)
		}
	}
	h.Schedule(ada, other.ID, "later", 3*time.Hour)
	if _, err := h.Reminders.Remind(ada, reminders.NewReminder{Text: "soon", RemindAt: h.Now.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	h.Now = h.Now.Add(time.Hour)
	h.Run()
	got, err := h.Summary(ada)
	if err != nil || got.Drafts != 2 || got.Scheduled != 1 || got.DueReminders != 1 || len(got.DraftChannels) != 2 {
		t.Errorf("summary: %+v, %v", got, err)
	}
	key := identity.WithPrincipal(t.Context(), identity.Principal{UserID: adaID, Role: identity.RoleMember, KeyID: uuid.NewV7(), Channels: []uuid.UUID{mine.ID}})
	limited, _ := h.Summary(key)
	if limited.Drafts != 1 || limited.Scheduled != 0 || limited.DueReminders != 0 || !slices.Equal(limited.DraftChannels, []uuid.UUID{mine.ID}) {
		t.Errorf("for a key limited to #mine: %+v", limited)
	}
}

// invalid is the refusal of a cursor by any of the three lists' modules.
func invalid(err error) bool {
	return errors.Is(err, drafts.ErrInvalidInput) || errors.Is(err, scheduledmessages.ErrInvalidInput) || errors.Is(err, reminders.ErrInvalidInput)
}
