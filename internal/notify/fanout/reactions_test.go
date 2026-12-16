// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package fanout_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/notifytest"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
)

// reactions is a message of ada's in a conversation with bob and cyd, and
// the reactions chat holds on it.
type reactions struct {
	h                *notifytest.Harness
	ada              context.Context
	adaID, bob, cyd  uuid.UUID
	channel, message uuid.UUID
}

func newReactions(t *testing.T) *reactions {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	_, bob := h.Person()
	_, cyd := h.Person()
	r := &reactions{h: h, ada: ada, adaID: adaID, bob: bob, cyd: cyd}
	r.channel = h.Channel(adaID, bob, cyd)
	r.message = uuid.NewV7()
	return r
}

// react has who add emoji at the harness's time, plus a second per
// reaction before, and delivers chat's request.
func (r *reactions) react(who uuid.UUID, emoji string, assistant bool) {
	r.h.Now = r.h.Now.Add(time.Second)
	r.h.Conversations.ReactionsTo[r.message] = append(r.h.Conversations.ReactionsTo[r.message],
		notify.Reaction{UserID: who, Emoji: emoji, At: r.h.Now, Assistant: assistant})
	r.deliver(who)
}

// unreact takes all of who's reactions back and delivers chat's request.
func (r *reactions) unreact(who uuid.UUID) {
	var kept []notify.Reaction
	for _, x := range r.h.Conversations.ReactionsTo[r.message] {
		if x.UserID != who {
			kept = append(kept, x)
		}
	}
	r.h.Conversations.ReactionsTo[r.message] = kept
	r.deliver(who)
}

func (r *reactions) deliver(who uuid.UUID) {
	r.h.Deliver(notify.Request{
		ID: notify.ReactionRequestID(r.message, r.adaID), ChannelID: r.channel, MessageID: r.message, ActorID: who,
		Recipients: []notify.Recipient{{UserID: r.adaID, Source: notify.SourceReaction}},
	})
}

// entries are ada's notifications.
func (r *reactions) entries() []notify.Notification {
	return r.h.List(r.ada).Items
}

func TestReactionsToOnesMessageAreOneEntryThatNewReactionsMakeUnreadAgain(t *testing.T) {
	r := newReactions(t)
	r.react(r.bob, "👍", false)
	r.react(r.cyd, "🎉", false)
	r.deliver(r.cyd) // the relay delivers again: no news

	got := r.entries()
	if len(got) != 1 || got[0].Source != notify.SourceReaction || got[0].ActorID != r.cyd || !got[0].Unread() {
		t.Fatalf("entries = %+v, want one unread entry naming cyd last", got)
	}
	shown := got[0].Reactions
	if len(shown.Emoji) != 2 || shown.Emoji[0] != "👍" || len(shown.People) != 2 || shown.People[0] != r.cyd {
		t.Errorf("shown = %+v, want 👍 🎉 by cyd, then bob", shown)
	}
	if l := r.h.List(r.ada); l.Unread != 0 {
		t.Errorf("unread count = %d: reactions count toward no badge", l.Unread)
	}
	if err := r.h.Inbox.MarkRead(r.ada, got[0].ID); err != nil {
		t.Fatal(err)
	}
	// A mention after it, then a new reaction: the entry comes back unread,
	// above the mention, as the news it is.
	r.h.Deliver(r.h.Message(r.channel, r.bob, notify.Recipient{UserID: r.adaID, Source: notify.SourceMention}))
	r.h.Store.Events()
	r.react(r.bob, "❤️", false)
	again := r.entries()
	if len(again) != 2 || again[0].RequestID != got[0].RequestID || !again[0].Unread() || again[0].ActorID != r.bob {
		t.Errorf("after a new reaction: %+v, want the entry unread on top, naming bob", again)
	}
	events := r.h.Store.Events()
	if len(events) != 1 || events[0].Type != notify.NotificationCreated || events[0].NotificationID != again[0].ID {
		t.Errorf("events = %+v, want notification.created of the entry, which web push hears", events)
	}
}

func TestOnesOwnReactionAndAnAssistantsCountNotUnlessChosen(t *testing.T) {
	r := newReactions(t)
	r.react(r.adaID, "👍", false)
	bot := uuid.NewV7()
	r.react(bot, "👀", true)
	if got := r.entries(); len(got) != 0 {
		t.Fatalf("entries = %+v, want none of one's own or an assistant's", got)
	}
	r.h.Update(r.ada, preferences.SettingsChange{Level: notify.LevelMentions, TimeZone: "UTC", AssistantReactions: new(true)})
	r.react(bot, "✅", true)
	if got := r.entries(); len(got) != 1 || got[0].ActorID != bot || len(got[0].Reactions.People) != 1 {
		t.Errorf("entries = %+v, want the assistant's, without ada's own", got)
	}
}

func TestAReactionTakenBackLeavesTheEntryWhichGoesWithTheLast(t *testing.T) {
	r := newReactions(t)
	r.react(r.bob, "👍", false)
	r.react(r.cyd, "🎉", false)
	r.h.Store.Events()
	r.unreact(r.cyd)
	got := r.entries()
	if len(got) != 1 || len(got[0].Reactions.People) != 1 || got[0].Reactions.People[0] != r.bob {
		t.Fatalf("entries = %+v, want bob's alone", got)
	}
	events := r.h.Store.Events()
	if len(events) != 1 || events[0].Type != notify.NotificationChanged || events[0].Topic != notify.UserTopic(r.adaID) {
		t.Errorf("events = %+v, want notification.changed to ada", events)
	}
	r.unreact(r.bob)
	if all := r.h.Store.All(); len(all) != 0 {
		t.Errorf("stored = %+v, want the entry gone with its last reaction", all)
	}
}

func TestMutedConversationsAndTheChoiceOffTellNothing(t *testing.T) {
	r := newReactions(t)
	if _, err := r.h.Preferences.SetChannel(r.ada, notify.ChannelSettings{ChannelID: r.channel, Muted: true}); err != nil {
		t.Fatal(err)
	}
	r.react(r.bob, "👍", false)
	if got := r.entries(); len(got) != 0 {
		t.Errorf("muted: %+v, want nothing", got)
	}
	other := newReactions(t)
	other.h.Update(other.ada, preferences.SettingsChange{Level: notify.LevelMentions, TimeZone: "UTC", Reactions: new(notify.ReactionsOff)})
	other.react(other.bob, "👍", false)
	if got := other.entries(); len(got) != 0 {
		t.Errorf("off: %+v, want nothing", got)
	}
}

func TestReadingTheConversationLeavesTheEntryUnread(t *testing.T) {
	r := newReactions(t)
	r.react(r.bob, "👍", false)
	r.h.Deliver(notify.Seen{UserID: r.adaID, ChannelID: r.channel, UpTo: uuid.Max()})
	if got := r.entries(); len(got) != 1 || !got[0].Unread() {
		t.Errorf("entries = %+v, want the entry unread: reading shows no reaction", got)
	}
}

func TestATakenBackReactionLeavesTheLatestWhoStillCountsNamed(t *testing.T) {
	r := newReactions(t)
	r.react(r.bob, "👍", false)
	r.react(r.cyd, "🎉", false)
	r.unreact(r.cyd)
	if all := r.h.Store.All(); len(all) != 1 || all[0].ActorID != r.bob {
		t.Errorf("stored = %+v, want the entry naming bob", all)
	}
}

// An author who left the conversation, or was removed from it, learns of
// no reactor after: the next change deletes the entry.
func TestAnAuthorWhoLeftLosesTheEntry(t *testing.T) {
	r := newReactions(t)
	r.react(r.bob, "👍", false)
	r.h.Conversations.MembersOf[r.channel] = []uuid.UUID{r.bob, r.cyd}
	r.h.Deliver(notify.Gone{UserID: r.adaID, ChannelID: r.channel})
	r.react(r.cyd, "🎉", false)
	if all := r.h.Store.All(); len(all) != 0 {
		t.Errorf("stored = %+v, want the entry gone", all)
	}
}

// Off and mute end the entries there are, and a reaction after tells
// nothing, not even that the list changed.
func TestOffAndMuteEndTheEntriesThereAre(t *testing.T) {
	for _, quiet := range []string{"off", "mute"} {
		r := newReactions(t)
		r.react(r.bob, "👍", false)
		if quiet == "off" {
			r.h.Update(r.ada, preferences.SettingsChange{Level: notify.LevelMentions, TimeZone: "UTC", Reactions: new(notify.ReactionsOff)})
		} else if _, err := r.h.Preferences.SetChannel(r.ada, notify.ChannelSettings{ChannelID: r.channel, Muted: true}); err != nil {
			t.Fatal(err)
		}
		if all := r.h.Store.All(); len(all) != 0 {
			t.Errorf("%s: stored = %+v, want the entry gone", quiet, all)
		}
		r.h.Store.Events()
		r.react(r.cyd, "🎉", false)
		if all, events := r.h.Store.All(), r.h.Store.Events(); len(all) != 0 || len(events) != 0 {
			t.Errorf("%s: stored %+v, events %+v; want nothing", quiet, all, events)
		}
	}
}
