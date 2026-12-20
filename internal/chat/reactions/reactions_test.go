// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reactions_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/reactions"
)

func TestReactionsAddUpPerEmoji(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	bob, bobID := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // the reactions below need it
	m := h.Post(ada, c.ID, "Ship it?")

	h.react(bob, m.ID, "👍")
	h.react(ada, m.ID, "🎉")
	h.react(ada, m.ID, "👍")
	h.react(ada, m.ID, "👍") // again: no change

	got := h.reactions(bob, m.ID)
	want := []chat.ReactionSummary{
		{Emoji: "👍", UserIDs: []uuid.UUID{bobID, adaID}, Reacted: true},
		{Emoji: "🎉", UserIDs: []uuid.UUID{adaID}},
	}
	if !equalReactions(got, want) {
		t.Errorf("bob sees %+v", got)
	}

	if err := h.service.Unreact(bob, m.ID, "👍"); err != nil {
		t.Fatal(err)
	}
	if err := h.service.Unreact(bob, m.ID, "👍"); err != nil {
		t.Errorf("taking back an absent reaction: %v", err)
	}
	if got := h.reactions(ada, m.ID); len(got) != 2 || !slices.Equal(got[0].UserIDs, []uuid.UUID{adaID}) || !got[0].Reacted {
		t.Errorf("after bob took his back: %+v", got)
	}
}

func TestAReactionIsNoUnreadMessage(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // the reaction below needs it
	m := h.Post(ada, c.ID, "hello")
	h.react(bob, m.ID, "👋")
	mine, err := h.Channels.MyChannels(ada, uuid.UUID{}, 0, nil)
	if err != nil || len(mine.Items) != 1 || mine.Items[0].Unread {
		t.Errorf("ada's unread after a reaction: %+v, %v", mine.Items, err)
	}
}

func TestWhoMayReact(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	visitor, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	m := h.Post(ada, c.ID, "hello")
	gone := h.Post(ada, c.ID, "gone")
	h.Messages.Delete(ada, gone.ID) //nolint:errcheck // the reaction below shows it
	private := h.Channel(ada, "team", chat.KindPrivate)
	secret := h.Post(ada, private.ID, "secret")

	cases := []struct {
		name string
		err  error
		do   func() error
	}{
		{"a reader who is no member", chat.ErrForbidden, func() error { return h.service.React(visitor, m.ID, "👍") }},
		{"an outsider of a private channel", chat.ErrNotFound, func() error { return h.service.React(visitor, secret.ID, "👍") }},
		{"a deleted message", chat.ErrConflict, func() error { return h.service.React(ada, gone.ID, "👍") }},
		{"text", chat.ErrInvalidInput, func() error { return h.service.React(ada, m.ID, "ok") }},
		{"a name", chat.ErrInvalidInput, func() error { return h.service.React(ada, m.ID, ":tada:") }},
		{"no message", chat.ErrNotFound, func() error { return h.service.React(ada, uuid.NewV7(), "👍") }},
	}
	for _, tc := range cases {
		if err := tc.do(); !errors.Is(err, tc.err) {
			t.Errorf("%s: %v, want %v", tc.name, err, tc.err)
		}
	}

	archived := true
	h.Channels.UpdateChannel(ada, c.ID, channels.ChannelChange{Archived: &archived}) //nolint:errcheck // the reaction below shows it
	if err := h.service.React(ada, m.ID, "👍"); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("in an archived channel: %v", err)
	}
}

func TestAMessageHoldsAtMostFiftyEmoji(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // the reactions below need it
	m := h.Post(ada, c.ID, "hello")
	for i := range reactions.MaxEmojiPerMessage {
		h.react(ada, m.ID, string(rune(0x1f600+i)))
	}
	if err := h.service.React(ada, m.ID, "🚀"); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("a 51st emoji: %v", err)
	}
	if err := h.service.React(bob, m.ID, "😀"); err != nil {
		t.Errorf("one more person with a used emoji: %v", err)
	}
}

func TestDeletingAMessageDeletesItsReactions(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	m := h.Post(ada, c.ID, "hello")
	h.react(ada, m.ID, "👍")
	if err := h.Messages.Delete(ada, m.ID); err != nil {
		t.Fatal(err)
	}
	if got := h.reactions(ada, m.ID); len(got) != 0 {
		t.Errorf("a deleted message shows %+v", got)
	}
	if err := h.service.Unreact(ada, m.ID, "👍"); err != nil {
		t.Errorf("taking back a deleted reaction: %v", err)
	}
}

func (h *harness) react(ctx context.Context, id uuid.UUID, emoji string) {
	h.T.Helper()
	// A second apart, as people react: the store lists them by time.
	h.Now = h.Now.Add(time.Second)
	if err := h.service.React(ctx, id, emoji); err != nil {
		h.T.Fatalf("react %s: %v", emoji, err)
	}
}

func (h *harness) reactions(ctx context.Context, id uuid.UUID) []chat.ReactionSummary {
	h.T.Helper()
	m, err := h.service.Message(ctx, id)
	if err != nil {
		h.T.Fatal(err)
	}
	return m.Reactions
}

func equalReactions(a, b []chat.ReactionSummary) bool {
	return fmt.Sprint(a) == fmt.Sprint(b)
}

// internal/chat/emoji tests which texts are one emoji; here every way of
// writing one is the same reaction, to add and to take back.
func TestEveryFormOfAnEmojiIsOneReaction(t *testing.T) {
	const bare, emojiStyle, textStyle = "\u2764", "\u2764\ufe0f", "\u2764\ufe0e"
	h := newHarness(t)
	ada, adaID := h.Member()
	bob, bobID := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // the reactions below need it
	m := h.Post(ada, c.ID, "hello")
	h.react(ada, m.ID, bare)
	h.react(bob, m.ID, emojiStyle)
	h.react(ada, m.ID, textStyle) // again: no change

	want := []chat.ReactionSummary{{Emoji: emojiStyle, UserIDs: []uuid.UUID{adaID, bobID}, Reacted: true}}
	if got := h.reactions(ada, m.ID); !equalReactions(got, want) {
		t.Errorf("one heart in three forms: %+v", got)
	}
	if err := h.service.Unreact(ada, m.ID, textStyle); err != nil {
		t.Fatal(err)
	}
	if err := h.service.Unreact(bob, m.ID, bare); err != nil {
		t.Fatal(err)
	}
	if got := h.reactions(ada, m.ID); len(got) != 0 {
		t.Errorf("after taking back in other forms: %+v", got)
	}

	for _, text := range []string{"", "a", "\U0001F44D\U0001F44D", "\U0001F1E6"} {
		if err := h.service.React(ada, m.ID, text); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("react %q: %v", text, err)
		}
		if err := h.service.Unreact(ada, m.ID, text); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("unreact %q: %v", text, err)
		}
	}
}

// A legal hold keeps a message with its reactions (docs/explanation/legal-holds.md): one taken
// back leaves the chat as any other, so no reader learns of the hold, and
// stays for the hold until it is released.
func TestAHeldReactionTakenBackStaysForTheHold(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	m := h.Post(ada, c.ID, "Ship it?")
	h.react(ada, m.ID, "👍")
	h.Holds.Now = chat.Held{{ID: uuid.NewV7(), Channels: []uuid.UUID{c.ID}}}
	if err := h.service.Unreact(ada, m.ID, "👍"); err != nil {
		t.Fatal(err)
	}
	if got := h.reactions(ada, m.ID); len(got) != 0 {
		t.Errorf("in the chat: %+v", got)
	}
	kept, _ := h.Store.HeldPartsOf(t.Context(), []uuid.UUID{m.ID})
	if r := kept.Reactions[m.ID]; len(r) != 1 || r[0].WithdrawnAt.IsZero() {
		t.Errorf("kept for the hold: %+v", kept)
	}
	if _, err := h.Store.ReleaseUnheld(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	if kept, _ := h.Store.HeldPartsOf(t.Context(), []uuid.UUID{m.ID}); len(kept.Reactions) != 0 {
		t.Errorf("after the hold: %+v", kept)
	}
}

// Taking a reaction back from a deleted message answers the same and
// tells nobody, held or not: the chat has none of its reactions, and a
// hold's keeping them apart shows nowhere.
func TestAReactionOfADeletedMessageIsTakenBackQuietly(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	free := h.Post(ada, c.ID, "Lunch?")
	h.Now = h.Now.Add(time.Minute)
	held := h.Post(ada, c.ID, "Ship it?")
	h.Holds.Now = chat.Held{{ID: uuid.NewV7(), Channels: []uuid.UUID{c.ID}, From: held.CreatedAt}}
	for _, m := range []chat.MessageView{free, held} {
		h.react(ada, m.ID, "👍")
		if err := h.Messages.Delete(ada, m.ID); err != nil {
			t.Fatal(err)
		}
		h.Store.Events()
		if err := h.service.Unreact(ada, m.ID, "👍"); err != nil {
			t.Errorf("%s: %v", m.ID, err)
		}
		if ev := h.Store.Events(); len(ev) != 0 {
			t.Errorf("%s: events %+v", m.ID, ev)
		}
	}
	if kept, _ := h.Store.HeldPartsOf(t.Context(), []uuid.UUID{held.ID}); len(kept.Reactions[held.ID]) != 1 {
		t.Errorf("the held one's reaction, kept: %+v", kept)
	}
}
