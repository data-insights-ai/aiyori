// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package record_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/memorytest"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
)

// bobsItem is an action item of Bob's in a channel of Ada's, due in a day.
func bobsItem(h *memorytest.Harness) (ada context.Context, adaID, bobID uuid.UUID, channelID uuid.UUID, item memory.Entry) {
	h.T.Helper()
	ada, adaID = h.Person()
	_, bobID = h.Person()
	general := h.Channel(ada, "general", bobID)
	said := h.Post(ada, general.ID, "Bob writes the notes")
	due := h.Now.Add(24 * time.Hour)
	item = h.Propose(ada, general.ID, memory.NewEntry{Kind: memory.KindActionItem, Text: "Write the notes", MessageID: said.ID, OwnerID: bobID, DueAt: due})
	item, err := h.Record.Confirm(ada, item.ID, memory.Change{})
	if err != nil {
		h.T.Fatal(err)
	}
	return ada, adaID, bobID, general.ID, item
}

// An item whose owner was erased or left the channel is still edited and
// closed: only giving it to someone checks who that is.
func TestAnItemOfAGoneOwnerIsSettled(t *testing.T) {
	closed := true
	text := "Write the release notes"
	for name, gone := range map[string]func(h *memorytest.Harness, ada context.Context, bobID, channelID uuid.UUID) error{
		"erased owner": func(h *memorytest.Harness, _ context.Context, bobID, _ uuid.UUID) error {
			_, err := h.Record.ErasePerson(t.Context(), bobID)
			return err
		},
		"owner left": func(h *memorytest.Harness, ada context.Context, bobID, channelID uuid.UUID) error {
			return h.ChatParts.RemoveMember(ada, channelID, bobID)
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := memorytest.NewHarness(t)
			ada, _, bobID, channelID, item := bobsItem(h)
			if err := gone(h, ada, bobID, channelID); err != nil {
				t.Fatal(err)
			}
			if _, err := h.Record.Update(ada, item.ID, memory.Change{Text: &text}); err != nil {
				t.Fatalf("edit: %v", err)
			}
			if _, err := h.Record.Update(ada, item.ID, memory.Change{Closed: &closed}); err != nil {
				t.Fatalf("close: %v", err)
			}
		})
	}
}

// A passed due date is no reminder to set again: an edit keeps the
// owner's reminder, a new owner gets none, and a proposal is not
// confirmed with it.
func TestAnOverdueItemKeepsItsReminder(t *testing.T) {
	h := memorytest.NewHarness(t)
	ada, adaID, _, channelID, item := bobsItem(h)
	h.Now = h.Now.Add(48 * time.Hour)
	text := "Write the notes at last"
	edited, err := h.Record.Update(ada, item.ID, memory.Change{Text: &text})
	if err != nil || edited.ReminderID != item.ReminderID {
		t.Fatalf("edit an overdue item = %+v, %v", edited, err)
	}
	moved, err := h.Record.Update(ada, item.ID, memory.Change{OwnerID: &adaID})
	if err != nil || moved.ReminderID != (uuid.UUID{}) {
		t.Fatalf("hand over an overdue item = %+v, %v", moved, err)
	}
	if mine, _ := h.Reminders.Reminders(ada, reminders.ReminderQuery{Limit: 10}); len(mine.Items) != 0 {
		t.Fatalf("Ada was reminded of a passed date: %+v", mine.Items)
	}
	said := h.Post(ada, channelID, "tomorrow")
	late := h.Propose(ada, channelID, memory.NewEntry{Kind: memory.KindActionItem, Text: "x", MessageID: said.ID, OwnerID: adaID, DueAt: h.Now.Add(time.Hour)})
	h.Now = h.Now.Add(2 * time.Hour)
	if _, err := h.Record.Confirm(ada, late.ID, memory.Change{}); !errors.Is(err, memory.ErrInvalidInput) || !strings.Contains(err.Error(), "dueAt") {
		t.Fatalf("a late confirm: %v", err)
	}
}

// An entry follows its message into retention: one proposed today of a
// message from last month goes with that message, not a month later.
func TestAnEntryExpiresWithItsMessage(t *testing.T) {
	h := memorytest.NewHarness(t)
	ada, _ := h.Person()
	general := h.Channel(ada, "general")
	said := h.Post(ada, general.ID, "we use Go")
	h.Now = h.Now.Add(30 * 24 * time.Hour)
	e := h.Propose(ada, general.ID, memory.NewEntry{Kind: memory.KindDecision, Text: "We use Go", MessageID: said.ID})
	if !e.MessageAt.Equal(said.CreatedAt) {
		t.Fatalf("message at %v, want %v", e.MessageAt, said.CreatedAt)
	}
	if n, err := h.Record.Expire(t.Context(), memory.Expiry{Before: said.CreatedAt.Add(time.Hour)}); err != nil || n != 1 {
		t.Fatalf("expire = %d, %v; want the entry gone with its message", n, err)
	}
}

// A deleted message takes its proposals and leaves the confirmed entries
// without the link.
func TestADeletedMessageLeavesTheConfirmedRecord(t *testing.T) {
	h := memorytest.NewHarness(t)
	ada, _ := h.Person()
	general := h.Channel(ada, "general")
	said := h.Post(ada, general.ID, "we use Go; who writes the notes?")
	kept := h.Propose(ada, general.ID, memory.NewEntry{Kind: memory.KindDecision, Text: "We use Go", MessageID: said.ID})
	h.Propose(ada, general.ID, memory.NewEntry{Kind: memory.KindQuestion, Text: "Who writes the notes?", MessageID: said.ID})
	if _, err := h.Record.Confirm(ada, kept.ID, memory.Change{}); err != nil {
		t.Fatal(err)
	}
	// While a legal hold keeps the message, its entries keep their link.
	h.Holds.Now = chat.Held{{Custodians: []uuid.UUID{said.AuthorID}}}
	if err := h.Record.ForgetMessage(t.Context(), said.ID); err != nil {
		t.Fatal(err)
	}
	if page, _ := h.Record.Entries(ada, general.ID, memory.Filter{}, uuid.UUID{}, 0); len(page.Items) != 2 {
		t.Fatalf("under a hold the record = %+v", page.Items)
	}
	h.Holds.Now = nil
	if err := h.Record.ForgetMessage(t.Context(), said.ID); err != nil {
		t.Fatal(err)
	}
	page, _ := h.Record.Entries(ada, general.ID, memory.Filter{}, uuid.UUID{}, 0)
	if len(page.Items) != 1 || page.Items[0].ID != kept.ID || page.Items[0].MessageID != (uuid.UUID{}) {
		t.Fatalf("record = %+v", page.Items)
	}
	text := "We use Go 1.27"
	if _, err := h.Record.Update(ada, kept.ID, memory.Change{Text: &text}); err != nil {
		t.Fatalf("edit an unlinked entry: %v", err)
	}
}

// Only a person owns an action item, whoever sets the owner: a person
// confirming a proposal or editing a confirmed item cannot hand it to an
// assistant, a member of the channel or not.
func TestNoAssistantOwnsAnActionItem(t *testing.T) {
	h := memorytest.NewHarness(t)
	ada, adaID := h.Person()
	_, botID := h.Assistant(uuid.UUID{})
	general := h.Channel(ada, "general", botID)
	said := h.Post(ada, general.ID, "someone books the room")
	item := h.Propose(ada, general.ID, memory.NewEntry{Kind: memory.KindActionItem, Text: "Book the room", MessageID: said.ID})
	due := h.Now.Add(24 * time.Hour)
	if _, err := h.Record.Confirm(ada, item.ID, memory.Change{OwnerID: &botID, DueAt: &due}); !errors.Is(err, memory.ErrInvalidInput) {
		t.Fatalf("confirmed for an assistant: %v", err)
	}
	if _, err := h.Record.Confirm(ada, item.ID, memory.Change{OwnerID: &adaID, DueAt: &due}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Record.Update(ada, item.ID, memory.Change{OwnerID: &botID}); !errors.Is(err, memory.ErrInvalidInput) {
		t.Errorf("handed to an assistant: %v", err)
	}
}
