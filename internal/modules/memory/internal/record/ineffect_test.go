// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package record_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/memorytest"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// In a channel that acts, an entry in effect counts as a confirmed one
// does, though no person confirmed it: its owner is told and reminded,
// it comes due for the event rules, whoever may post closes it, and a
// deleted message leaves it without the link.
func TestAnEntryInEffectCountsAsAConfirmedOne(t *testing.T) {
	h := memorytest.NewHarness(t)
	ada, adaID := h.Person()
	bob, bobID := h.Person()
	bot, botID := h.Assistant(uuid.UUID{})
	general := h.Channel(ada, "general", botID, bobID)
	said := h.Post(ada, general.ID, "<@"+bobID.String()+"> please update the changelog by Monday, and can you check the backups?")
	answer := h.Post(bot, general.ID, "Noted.")
	due := h.Now.Add(72 * time.Hour)
	got, err := h.Record.Propose(bot, memory.Proposal{ChannelID: general.ID, For: adaID, RunID: answer.ID,
		Material: []memory.Material{{Origin: memory.Origin{Kind: memory.OriginMessage, ID: said.ID.String()}}}, Entries: []memory.NewEntry{
			{Kind: memory.KindActionItem, Text: "Update the changelog", MessageID: said.ID, OwnerID: bobID, DueAt: due},
			{Kind: memory.KindQuestion, Text: "Are the backups fine?", MessageID: said.ID, OwnerID: bobID},
		}})
	if err != nil {
		t.Fatal(err)
	}
	item, question := got[0], got[1]
	if !item.InEffect() || !question.InEffect() || item.ReminderID == (uuid.UUID{}) {
		t.Fatalf("entries %+v", got)
	}
	asked := h.Requests(notify.Source("actionItem"))
	if len(asked) != 1 || asked[0].Recipients[0].UserID != bobID {
		t.Errorf("inbox requests %+v", asked)
	}
	page, err := h.Reminders.Reminders(bob, reminders.ReminderQuery{Limit: 10})
	if err != nil || len(page.Items) != 1 || !page.Items[0].RemindAt.Equal(due) {
		t.Errorf("Bob's reminders %+v, %v", page.Items, err)
	}
	questions, err := h.Record.FollowUpsDue(t.Context(), general.ID, memory.KindQuestion, h.Now.Add(-time.Hour), h.Now.Add(time.Minute), uuid.UUID{}, 10)
	if err != nil || len(questions) != 1 || questions[0].ID != question.ID {
		t.Errorf("due questions %+v, %v", questions, err)
	}
	items, err := h.Record.FollowUpsDue(t.Context(), general.ID, memory.KindActionItem, due.Add(-time.Minute), due.Add(time.Minute), uuid.UUID{}, 10)
	if err != nil || len(items) != 1 || items[0].ID != item.ID {
		t.Errorf("due items %+v, %v", items, err)
	}
	// It waits for nobody, yet whoever keeps it confirms it among the
	// proposals.
	if waiting, err := h.Record.Waiting(ada, uuid.UUID{}, time.Time{}, uuid.UUID{}, 10); err != nil || len(waiting) != 0 {
		t.Errorf("waits for Ada: %+v, %v", waiting, err)
	}
	if confirmed, err := h.Record.Accept(ada, item.ID, memory.Change{}); err != nil || confirmed.State != memory.StateConfirmed {
		t.Errorf("confirm among the proposals: %+v, %v", confirmed, err)
	}
	closed := true
	if _, err := h.Record.Update(bob, question.ID, memory.Change{Closed: &closed}); err != nil {
		t.Errorf("close the question: %v", err)
	}
	if err := h.Record.ForgetMessage(t.Context(), said.ID); err != nil {
		t.Fatal(err)
	}
	entries, err := h.Record.Entries(ada, general.ID, memory.Filter{}, uuid.UUID{}, 0)
	if err != nil || len(entries.Items) != 2 || entries.Items[0].MessageID != (uuid.UUID{}) || entries.Items[1].MessageID != (uuid.UUID{}) {
		t.Errorf("after the message went: %+v, %v", entries.Items, err)
	}
}
