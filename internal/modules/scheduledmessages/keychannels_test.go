// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scheduledmessages_test

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages/scheduledmessagestest"
)

// A key limited to channels reaches only what is in them (ADR 0009): the
// rest answers ErrNotFound, lists leave it out, and a text reminder,
// which is in no channel, is refused.
func TestAKeyLimitedToAChannelReachesOnlyItsItems(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	ada, adaID := h.Person()
	mine, other := h.Channel(ada, "mine"), h.Channel(ada, "other")
	scopes := []string{identity.ScopeChatRead, identity.ScopeChatWrite, identity.ScopeScheduleRead, identity.ScopeScheduleWrite}
	keyID := uuid.NewV7()
	h.Accounts.Keys[keyID] = scopes
	principal := identity.Principal{UserID: adaID, Role: identity.RoleMember, KeyID: keyID, Scopes: scopes, Channels: []uuid.UUID{mine.ID}}
	key := identity.WithPrincipal(t.Context(), principal)
	soon := h.Now.Add(time.Hour)
	draft, _, _ := h.Drafts.SaveDraft(ada, drafts.Place{ChannelID: other.ID}, "elsewhere")
	sched := h.Schedule(ada, other.ID, "elsewhere", time.Hour)
	h.Schedule(ada, mine.ID, "here", time.Hour)
	r, _ := h.Reminders.Remind(ada, reminders.NewReminder{MessageID: h.Post(ada, other.ID, "x").ID, RemindAt: soon})
	text, _ := h.Reminders.Remind(ada, reminders.NewReminder{Text: "call Bob", RemindAt: soon})

	for name, err := range map[string]error{
		"draft at":          errOf(h.Drafts.DraftAt(key, drafts.Place{ChannelID: other.ID})),
		"delete draft":      h.Drafts.DeleteDraft(key, draft.ID),
		"scheduled message": errOf(h.Service.ScheduledMessage(key, sched.ID)),
		"cancel":            h.Service.CancelScheduled(key, sched.ID),
		"edit":              errOf(h.Service.UpdateScheduled(key, sched.ID, scheduledmessages.ScheduledChange{Markdown: new("x")})),
		"reminder":          errOf(h.Reminders.Reminder(key, r.ID)),
		"text reminder":     errOf(h.Reminders.Reminder(key, text.ID)),
		"snooze":            errOf(h.Reminders.UpdateReminder(key, r.ID, reminders.ReminderChange{RemindAt: &soon})),
		"done":              h.Reminders.CompleteReminder(key, r.ID),
	} {
		if !errors.Is(err, scheduledmessages.ErrNotFound) && !errors.Is(err, drafts.ErrNotFound) && !errors.Is(err, reminders.ErrNotFound) {
			t.Errorf("%s: %v, want ErrNotFound", name, err)
		}
	}
	if page, _ := h.Service.ScheduledMessages(key, "", 0); len(page.Items) != 1 || page.Items[0].ChannelID != mine.ID {
		t.Errorf("scheduled list: %+v", page.Items)
	}
	if page, _ := h.Reminders.Reminders(key, reminders.ReminderQuery{}); len(page.Items) != 0 {
		t.Errorf("reminders: %+v", page.Items)
	}
	if _, err := h.Reminders.Remind(key, reminders.NewReminder{Text: "x", RemindAt: soon}); !errors.Is(err, reminders.ErrForbidden) {
		t.Errorf("a text reminder: %v", err)
	}
}

// The store leaves out what a limited key does not reach, so its pages
// are full.
func TestALimitedKeysPagesAreFull(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	ada, adaID := h.Person()
	mine, other := h.Channel(ada, "mine"), h.Channel(ada, "other")
	h.Schedule(ada, other.ID, "hidden", time.Hour)
	seen := h.Schedule(ada, mine.ID, "seen", time.Hour)
	h.Schedule(ada, other.ID, "hidden too", time.Hour)
	last := h.Schedule(ada, mine.ID, "seen too", time.Hour)
	key := identity.WithPrincipal(t.Context(), identity.Principal{UserID: adaID, Role: identity.RoleMember, KeyID: uuid.NewV7(), Channels: []uuid.UUID{mine.ID}})
	first, _ := h.Service.ScheduledMessages(key, "", 1)
	if len(first.Items) != 1 || first.Items[0].ID != seen.ID || first.Next == "" {
		t.Fatalf("first page: %+v", first)
	}
	if second, _ := h.Service.ScheduledMessages(key, first.Next, 1); len(second.Items) != 1 || second.Items[0].ID != last.ID || second.Next != "" {
		t.Errorf("second page: %+v", second)
	}
}

func errOf[T any](_ T, err error) error { return err }
