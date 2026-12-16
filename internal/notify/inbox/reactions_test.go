// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package inbox_test

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/notifytest"
)

// reacted stores the entry about the reactions to message of the
// recipient's, as fanout does.
func reacted(t *testing.T, h *notifytest.Harness, recipient, channel, message uuid.UUID) notify.Notification {
	t.Helper()
	n := notify.Notification{
		ID: uuid.NewV7(), RecipientID: recipient, RequestID: notify.ReactionRequestID(message, recipient), Source: notify.SourceReaction,
		ChannelID: channel, MessageID: message, CreatedAt: h.Now,
	}
	if _, err := h.Store.InsertNotification(t.Context(), n); err != nil {
		t.Fatal(err)
	}
	return n
}

// The inbox lists the entries about reactions apart, which no badge
// counts, each with the reactions it shows.
func TestTheInboxListsReactionsApart(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	_, bobID := h.Person()
	c, message := h.Channel(adaID, bobID), uuid.NewV7()
	h.Conversations.ReactionsTo[message] = []notify.Reaction{{UserID: bobID, Emoji: "👍", At: h.Now}}
	n := reacted(t, h, adaID, c, message)

	in, err := h.Inbox.Inbox(ada)
	if err != nil {
		t.Fatal(err)
	}
	if len(in.Reactions) != 1 || in.Reactions[0].ID != n.ID || len(in.Notifications) != 0 || len(in.Mentions) != 0 {
		t.Fatalf("inbox = %+v, want the entry under reactions alone", in)
	}
	if got := in.Reactions[0].Reactions; len(got.People) != 1 || got.People[0] != bobID || got.Emoji[0] != "👍" {
		t.Errorf("shown = %+v, want bob's 👍", got)
	}
}

// A guest's entry names only the members of the conversation, whom it
// may see, and one whose reactors it may see none of is left out.
func TestAGuestSeesOnlyReactorsItMaySee(t *testing.T) {
	h := notifytest.NewHarness(t)
	guest, guestID := h.Person()
	h.Conversations.Guests[guestID] = true
	_, bobID := h.Person()
	_, goneID := h.Person()
	c := h.Channel(guestID, bobID)
	both, onlyGone := uuid.NewV7(), uuid.NewV7()
	h.Conversations.ReactionsTo[both] = []notify.Reaction{{UserID: goneID, Emoji: "🎉", At: h.Now}, {UserID: bobID, Emoji: "👍", At: h.Now}}
	h.Conversations.ReactionsTo[onlyGone] = []notify.Reaction{{UserID: goneID, Emoji: "🎉", At: h.Now}}
	reacted(t, h, guestID, c, both)
	reacted(t, h, guestID, c, onlyGone)

	got := h.List(guest).Items
	if len(got) != 1 || got[0].MessageID != both {
		t.Fatalf("entries = %+v, want only the one with a reactor the guest may see", got)
	}
	if shown := got[0].Reactions; len(shown.People) != 1 || shown.People[0] != bobID || len(shown.Emoji) != 1 {
		t.Errorf("shown = %+v, want bob's 👍 alone", shown)
	}
}

// An entry whose conversation the person left, turned off or muted shows
// no reactor, should it outlive the change that deletes it.
func TestAnEntryThePersonMayNoLongerSeeIsLeftOut(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	_, bobID := h.Person()
	left, muted, kept := h.Channel(bobID), h.Channel(adaID, bobID), h.Channel(adaID, bobID)
	if err := h.Store.SaveChannelSettings(t.Context(), adaID, notify.ChannelSettings{ChannelID: muted, Muted: true}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []uuid.UUID{left, muted, kept} {
		message := uuid.NewV7()
		h.Conversations.ReactionsTo[message] = []notify.Reaction{{UserID: bobID, Emoji: "👍", At: h.Now}}
		reacted(t, h, adaID, c, message)
	}
	got := h.List(ada).Items
	if len(got) != 1 || got[0].ChannelID != kept {
		t.Errorf("entries = %+v, want the one of the conversation ada still hears of", got)
	}
	st := notify.DefaultSettings(adaID)
	st.Reactions = notify.ReactionsOff
	if err := h.Store.SaveSettings(t.Context(), st, h.Now); err != nil {
		t.Fatal(err)
	}
	if got := h.List(ada).Items; len(got) != 0 {
		t.Errorf("entries with reactions off = %+v, want none", got)
	}
}

// Entries about reactions have a depth of their own in the inbox, so
// many of them crowd out no mention.
func TestManyReactionsCrowdOutNoMention(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	_, bobID := h.Person()
	c := h.Channel(adaID, bobID)
	h.Deliver(h.Message(c, bobID, notify.Recipient{UserID: adaID, Source: notify.SourceMention}))
	for range 250 {
		message := uuid.NewV7()
		h.Conversations.ReactionsTo[message] = []notify.Reaction{{UserID: bobID, Emoji: "👍", At: h.Now}}
		reacted(t, h, adaID, c, message)
	}
	in, err := h.Inbox.Inbox(ada)
	if err != nil {
		t.Fatal(err)
	}
	if len(in.Mentions) != 1 || len(in.Reactions) != 200 {
		t.Errorf("inbox: %d mentions, %d reactions; want the mention and 200 reactions", len(in.Mentions), len(in.Reactions))
	}
}
