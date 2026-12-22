// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package record_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/memorytest"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// In a channel that proposes, an assistant proposes entries from a
// thread; nothing counts until a person confirms it, a rejected one is
// gone, and only people confirm.
func TestOnlyConfirmedEntriesAreKeptWhereTheChannelProposes(t *testing.T) {
	h := memorytest.NewHarness(t)
	ada, adaID := h.Person()
	bot, botID := h.Assistant(uuid.UUID{})
	general := h.Channel(ada, "general", botID)
	if _, err := h.ChatParts.UpdateChannel(ada, general.ID, channels.ChannelChange{Autonomy: new(identity.AutonomyPropose)}); err != nil {
		t.Fatal(err)
	}
	said := h.Post(ada, general.ID, "We ship on Friday. Who writes the notes?")

	proposed, err := h.Record.Propose(bot, memory.Proposal{ChannelID: general.ID, For: adaID, Entries: []memory.NewEntry{
		{Kind: memory.KindDecision, Text: "We ship on Friday", MessageID: said.ID},
		{Kind: memory.KindQuestion, Text: "Who writes the release notes?", MessageID: said.ID},
	}})
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	if proposed[0].State != memory.StateProposed || proposed[0].ProposedBy != botID || proposed[0].RequestedBy != adaID {
		t.Fatalf("proposal = %+v", proposed[0])
	}
	if remembered, _ := h.Record.Remembered(bot, general.ID); len(remembered) != 0 {
		t.Fatalf("a run reads %d unconfirmed entries", len(remembered))
	}
	if _, err := h.Record.Confirm(bot, proposed[0].ID, memory.Change{}); !errors.Is(err, memory.ErrForbidden) {
		t.Fatalf("an assistant confirms: %v, want ErrForbidden", err)
	}
	if _, err := h.Record.Confirm(ada, proposed[0].ID, memory.Change{}); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	if err := h.Record.Delete(ada, proposed[1].ID); err != nil {
		t.Fatalf("reject: %v", err)
	}
	page, err := h.Record.Entries(ada, general.ID, memory.Filter{}, uuid.UUID{}, 0)
	if err != nil || len(page.Items) != 1 || page.Items[0].State != memory.StateConfirmed || page.Items[0].ConfirmedBy != adaID {
		t.Fatalf("entries = %+v, %v; want the confirmed decision only", page.Items, err)
	}
	if remembered, _ := h.Record.Remembered(bot, general.ID); len(remembered) != 1 || remembered[0].Text != "We ship on Friday" {
		t.Fatalf("remembered = %+v", remembered)
	}
	// Beside each, proposals.changed tells who decides; this counts the
	// entries' own.
	events := slices.DeleteFunc(h.Store.Events(), func(e memory.Event) bool { return e.Type != memory.EntriesChanged })
	changes := make([]memory.EntryChange, len(events))
	for i, e := range events {
		changes[i] = e.Change
	}
	want := []memory.EntryChange{memory.ChangeWritten, memory.ChangeWritten, memory.ChangeConfirmed, memory.ChangeRemoved}
	if !slices.Equal(changes, want) || events[0].Topic() != chat.ChannelTopic(general.ID) {
		t.Errorf("events = %+v, want one per change on the channel's topic, naming it", events)
	}
}

// A proposal stays within what the proposer reads: a message of the
// channel, a person as owner, a due date within a year.
func TestAProposalIsChecked(t *testing.T) {
	h := memorytest.NewHarness(t)
	ada, _ := h.Person()
	bot, botID := h.Assistant(uuid.UUID{})
	general := h.Channel(ada, "general", botID)
	secret := h.Channel(ada, "secret")
	here := h.Post(ada, general.ID, "here")
	elsewhere := h.Post(ada, secret.ID, "elsewhere")
	for name, n := range map[string]memory.NewEntry{
		"another channel's message": {Kind: memory.KindDecision, Text: "x", MessageID: elsewhere.ID},
		"no text":                   {Kind: memory.KindDecision, MessageID: here.ID},
		"an unknown kind":           {Kind: "wish", Text: "x", MessageID: here.ID},
		"an assistant as owner":     {Kind: memory.KindActionItem, Text: "x", MessageID: here.ID, OwnerID: botID},
		"a past due date":           {Kind: memory.KindActionItem, Text: "x", MessageID: here.ID, DueAt: h.Now.Add(-time.Hour)},
		"an owner on a decision":    {Kind: memory.KindDecision, Text: "x", MessageID: here.ID, OwnerID: uuid.NewV7()},
	} {
		if _, err := h.Record.Propose(bot, memory.Proposal{ChannelID: general.ID, Entries: []memory.NewEntry{n}}); !errors.Is(err, memory.ErrInvalidInput) {
			t.Errorf("%s: %v, want ErrInvalidInput", name, err)
		}
	}
	elsewhereProposal := memory.Proposal{ChannelID: secret.ID, Entries: []memory.NewEntry{{Kind: memory.KindDecision, Text: "x", MessageID: elsewhere.ID}}}
	_, err := h.Record.Propose(bot, elsewhereProposal)
	if !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("a channel the assistant does not read: %v, want chat.ErrNotFound", err)
	}
}

// A confirmed action item reaches its owner's inbox and reminds them on
// its date; done, it leaves both.
func TestAnActionItemRemindsItsOwner(t *testing.T) {
	h := memorytest.NewHarness(t)
	ada, adaID := h.Person()
	bob, bobID := h.Person()
	bot, botID := h.Assistant(uuid.UUID{})
	general := h.Channel(ada, "general", botID, bobID)
	said := h.Post(ada, general.ID, "Bob, please update the changelog by Monday")
	item := h.Propose(bot, general.ID, memory.NewEntry{Kind: memory.KindActionItem, Text: "Update the changelog", MessageID: said.ID})

	if _, err := h.Record.Confirm(ada, item.ID, memory.Change{}); !errors.Is(err, memory.ErrInvalidInput) {
		t.Fatalf("confirmed without owner and date: %v", err)
	}
	due := h.Now.Add(72 * time.Hour)
	confirmed, err := h.Record.Confirm(ada, item.ID, memory.Change{OwnerID: &bobID, DueAt: &due})
	if err != nil || confirmed.ReminderID == (uuid.UUID{}) {
		t.Fatalf("confirm = %+v, %v", confirmed, err)
	}
	asked := h.Requests(notify.Source("actionItem"))
	if len(asked) != 1 || asked[0].Recipients[0].UserID != bobID || asked[0].ActorID != adaID || asked[0].MessageID != said.ID {
		t.Fatalf("inbox requests = %+v", asked)
	}
	page, _ := h.Reminders.Reminders(bob, reminders.ReminderQuery{Limit: 10})
	if len(page.Items) != 1 || !page.Items[0].RemindAt.Equal(due) || page.Items[0].SetBy != adaID {
		t.Fatalf("Bob's reminders = %+v", page.Items)
	}

	closed := true
	if _, err := h.Record.Update(bob, item.ID, memory.Change{Closed: &closed}); err != nil {
		t.Fatalf("done: %v", err)
	}
	// The Gone goes out after the request it settles: the relay keeps the
	// order of one key.
	if gone := h.Gone(); len(gone) != 1 || gone[0].UserID != bobID || gone[0].RequestID != asked[0].ID || gone[0].Key() != asked[0].Key() {
		t.Fatalf("gone = %+v", gone)
	}
	if page, _ := h.Reminders.Reminders(bob, reminders.ReminderQuery{Limit: 10}); len(page.Items) != 0 {
		t.Fatalf("a done item still reminds: %+v", page.Items)
	}
	if remembered, _ := h.Record.Remembered(bot, general.ID); len(remembered) != 0 {
		t.Fatalf("a done item is remembered as open: %+v", remembered)
	}
}

// The owner must read the channel; a new owner hears of it and the old
// one's notification and reminder go.
func TestAnActionItemChangesOwner(t *testing.T) {
	h := memorytest.NewHarness(t)
	ada, adaID := h.Person()
	bob, bobID := h.Person()
	_, carolID := h.Person()
	general := h.Channel(ada, "general", bobID)
	said := h.Post(ada, general.ID, "someone books the room")
	item := h.Propose(ada, general.ID, memory.NewEntry{Kind: memory.KindActionItem, Text: "Book the room", MessageID: said.ID})
	due := h.Now.Add(24 * time.Hour)
	if _, err := h.Record.Confirm(ada, item.ID, memory.Change{OwnerID: &carolID, DueAt: &due}); !errors.Is(err, memory.ErrInvalidInput) {
		t.Fatalf("an owner outside the channel: %v", err)
	}
	if _, err := h.Record.Confirm(ada, item.ID, memory.Change{OwnerID: &adaID, DueAt: &due}); err != nil {
		t.Fatal(err)
	}
	adas := h.Requests(notify.Source("actionItem"))
	if len(adas) != 1 || adas[0].ActorID != (uuid.UUID{}) {
		t.Fatalf("own item = %+v, want Ada told without an actor", adas)
	}
	if _, err := h.Record.Update(ada, item.ID, memory.Change{OwnerID: &bobID}); err != nil {
		t.Fatalf("hand over: %v", err)
	}
	if asked := h.Requests(notify.Source("actionItem")); len(asked) != 2 || asked[1].Recipients[0].UserID != bobID {
		t.Fatalf("requests = %+v", asked)
	}
	if gone := h.Gone(); len(gone) != 1 || gone[0].UserID != adaID || gone[0].Key() != adas[0].Key() {
		t.Fatalf("gone = %+v", gone)
	}
	if mine, _ := h.Reminders.Reminders(ada, reminders.ReminderQuery{Limit: 10}); len(mine.Items) != 0 {
		t.Fatalf("Ada keeps %+v", mine.Items)
	}
	if theirs, _ := h.Reminders.Reminders(bob, reminders.ReminderQuery{Limit: 10}); len(theirs.Items) != 1 {
		t.Fatalf("Bob has %+v", theirs.Items)
	}
}

// Who only reads a public channel sees its record but does not keep it.
func TestReadersSeeButDoNotKeepTheRecord(t *testing.T) {
	h := memorytest.NewHarness(t)
	ada, _ := h.Person()
	bob, _ := h.Person()
	open, err := h.ChatParts.CreateChannel(ada, channels.NewChannel{Name: "open", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	said := h.Post(ada, open.ID, "we use Go")
	e := h.Propose(ada, open.ID, memory.NewEntry{Kind: memory.KindDecision, Text: "We use Go", MessageID: said.ID})
	if page, err := h.Record.Entries(bob, open.ID, memory.Filter{State: memory.StateProposed}, uuid.UUID{}, 0); err != nil || len(page.Items) != 1 {
		t.Fatalf("a reader lists %+v, %v", page.Items, err)
	}
	if _, err := h.Record.Confirm(bob, e.ID, memory.Change{}); !errors.Is(err, chat.ErrForbidden) {
		t.Fatalf("a reader confirms: %v, want chat.ErrForbidden", err)
	}
	stranger, _ := h.Person()
	secret := h.Channel(ada, "secret")
	hidden := h.Propose(ada, secret.ID, memory.NewEntry{Kind: memory.KindDecision, Text: "x", MessageID: h.Post(ada, secret.ID, "x").ID})
	if err := h.Record.Delete(stranger, hidden.ID); !errors.Is(err, memory.ErrNotFound) {
		t.Fatalf("a stranger deletes: %v, want ErrNotFound", err)
	}
}

// Retention removes old entries and their reminders; erasure keeps the
// entries without the person.
func TestEntriesFollowRetentionAndErasure(t *testing.T) {
	h := memorytest.NewHarness(t)
	ada, adaID := h.Person()
	bob, bobID := h.Person()
	general := h.Channel(ada, "general", bobID)
	said := h.Post(ada, general.ID, "Bob tests it")
	task := memory.NewEntry{Kind: memory.KindActionItem, Text: "Test it", MessageID: said.ID, OwnerID: bobID, DueAt: h.Now.Add(48 * time.Hour)}
	item := h.Propose(ada, general.ID, task)
	if _, err := h.Record.Confirm(ada, item.ID, memory.Change{}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Record.ErasePerson(t.Context(), adaID); err != nil {
		t.Fatal(err)
	}
	data, _ := h.Record.AllOf(t.Context(), bobID)
	if len(data.Entries) != 1 || data.Entries[0].ConfirmedBy != (uuid.UUID{}) || data.Entries[0].ProposedBy != (uuid.UUID{}) {
		t.Fatalf("after Ada's erasure Bob's export holds %+v", data.Entries)
	}
	h.Now = h.Now.Add(24 * time.Hour)
	// A legal hold on the channel keeps the entry of its message.
	h.Holds.Now = chat.Held{{Channels: []uuid.UUID{general.ID}}}
	if n, err := h.Record.Expire(t.Context(), memory.Expiry{Before: h.Now}); err != nil || n != 0 {
		t.Fatalf("expire under a hold = %d, %v", n, err)
	}
	h.Holds.Now = nil
	if n, err := h.Record.Expire(t.Context(), memory.Expiry{Before: h.Now}); err != nil || n != 1 {
		t.Fatalf("expire = %d, %v", n, err)
	}
	if page, _ := h.Reminders.Reminders(bob, reminders.ReminderQuery{Limit: 10}); len(page.Items) != 0 {
		t.Fatalf("an expired item still reminds: %+v", page.Items)
	}
}

// An answer held for the person who asked proposes nothing for the
// channel's record, which everyone there reads; before the hold it does.
func TestAHeldAnswerProposesNothing(t *testing.T) {
	h := memorytest.NewHarness(t)
	ada, adaID := h.Person()
	bot, botID := h.Assistant(uuid.UUID{})
	general := h.Channel(ada, "general", botID)
	asked := h.Post(ada, general.ID, chattest.Mention(botID)+" what did Grace write me?")
	if len(asked.Answers) != 1 {
		t.Fatalf("answers %v", asked.Answers)
	}
	reply := asked.Answers[0]
	proposal := memory.Proposal{
		ChannelID: general.ID, For: adaID, RunID: reply,
		Entries: []memory.NewEntry{{Kind: memory.KindDecision, Text: "We ship on Friday", MessageID: asked.ID}},
	}
	if _, err := h.Record.Propose(bot, proposal); err != nil {
		t.Fatalf("before the hold: %v", err)
	}
	if err := h.ChatParts.HoldAnswer(t.Context(), reply, adaID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Record.Propose(bot, proposal); !errors.Is(err, memory.ErrConflict) {
		t.Errorf("a held answer proposed: %v", err)
	}
}

// An erasure leaves the person's name on the entries of messages a legal
// hold keeps, by their channel or their author as custodian; the others
// name them no more (docs/explanation/legal-holds.md).
func TestAnErasureKeepsTheNamesOnHeldEntries(t *testing.T) {
	h := memorytest.NewHarness(t)
	ada, adaID := h.Person()
	bob, _ := h.Person()
	carol, carolID := h.Person()
	general := h.Channel(bob, "general", adaID, carolID)
	random := h.Channel(bob, "random", adaID, carolID)
	entry := func(author context.Context, channelID uuid.UUID) memory.Entry {
		said := h.Post(author, channelID, "Ada tests it")
		item := memory.NewEntry{Kind: memory.KindActionItem, Text: "Test it", MessageID: said.ID, OwnerID: adaID, DueAt: h.Now.Add(48 * time.Hour)}
		e := h.Propose(ada, channelID, item)
		confirmedEntry, err := h.Record.Confirm(ada, e.ID, memory.Change{})
		if err != nil {
			t.Fatal(err)
		}
		return confirmedEntry
	}
	inHeld, ofCustodian, free := entry(bob, general.ID), entry(carol, random.ID), entry(bob, random.ID)
	h.Holds.Now = chat.Held{{Channels: []uuid.UUID{general.ID}}, {Custodians: []uuid.UUID{carolID}}}

	kept, err := h.Record.ErasePerson(t.Context(), adaID)
	if err != nil || kept != 2 {
		t.Fatalf("erasure kept %d entries, %v; want the two held", kept, err)
	}
	for _, want := range []memory.Entry{inHeld, ofCustodian} {
		got, err := h.Store.Entry(t.Context(), want.ID)
		if err != nil || got.ProposedBy != adaID || got.ConfirmedBy != adaID || got.OwnerID != adaID {
			t.Errorf("a held entry after the erasure: %+v, %v", got, err)
		}
	}
	got, err := h.Store.Entry(t.Context(), free.ID)
	if err != nil || got.ProposedBy != (uuid.UUID{}) || got.ConfirmedBy != (uuid.UUID{}) || got.OwnerID != (uuid.UUID{}) {
		t.Errorf("an unheld entry after the erasure: %+v, %v", got, err)
	}
}
