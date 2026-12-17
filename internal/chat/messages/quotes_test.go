// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package messages_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/chattest/assistants"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

// A quote-reply copies the words as a Markdown quote, names the original,
// and mentions nobody the quote names: not the quoted author's mention,
// not the channel's.
func TestAQuoteReplyQuotesTheWordsAndMentionsNobodyAgain(t *testing.T) {
	h := chattest.NewStack(t)
	ada, adaID := h.Member()
	bob, bobID := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // posting below needs it
	original := h.Post(ada, c.ID, "Ship it, <@"+bobID.String()+">?\n\n`<@here>` <@channel>")

	q, err := h.Messages.Quote(bob, original.ID, messages.QuoteRequest{ChannelID: c.ID, Markdown: "Yes!"})
	if err != nil {
		t.Fatal(err)
	}
	want := "> Ship it, \\<@" + bobID.String() + ">?\n>\n> `<@here>` \\<@channel>\n\nYes!"
	if q.Markdown != want {
		t.Errorf("markdown\n%q, want\n%q", q.Markdown, want)
	}
	if q.Quote != (chat.Quote{MessageID: original.ID, AuthorID: adaID, CreatedAt: original.CreatedAt}) {
		t.Errorf("quote %+v", q.Quote)
	}
	if mentioned, _ := h.Store.MentionsOfMessage(t.Context(), q.ID); len(mentioned) != 0 {
		t.Errorf("the quote mentions %v", mentioned)
	}
	if b, _ := h.Store.BroadcastOf(t.Context(), q.ID); b != "" {
		t.Errorf("the quote broadcasts %q", b)
	}
	if got, _ := h.Service.Message(ada, q.ID); got.Quote.MessageID != original.ID {
		t.Errorf("read back: %+v", got.Quote)
	}
	if slices.Contains(h.Audit.Actions(), audit.MessageForwarded) {
		t.Error("a quote in its own channel is recorded as a forward")
	}
}

// A forward checks both ends: the original must be readable and the
// target writable; a forward out of its channel is audited with ids only.
func TestAForwardChecksAccessAtBothEnds(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	eve, _ := h.Member()
	secret := h.Channel(ada, "secret", chat.KindPrivate)
	if _, err := h.Channels.AddMember(ada, secret.ID, bobID); err != nil {
		t.Fatal(err)
	}
	original := h.Post(ada, secret.ID, "the plan")
	general := h.Channel(bob, "general", chat.KindPublic)

	if _, err := h.Messages.Quote(eve, original.ID, messages.QuoteRequest{ChannelID: general.ID}); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("an outsider forwards a private message: %v", err)
	}
	if _, err := h.Messages.Quote(ada, original.ID, messages.QuoteRequest{ChannelID: general.ID}); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("forwarding where one is no member: %v", err)
	}
	fwd, err := h.Messages.Quote(bob, original.ID, messages.QuoteRequest{ChannelID: general.ID})
	if err != nil {
		t.Fatal(err)
	}
	if fwd.ChannelID != general.ID || fwd.Markdown != "> the plan" {
		t.Errorf("forward %+v", fwd)
	}
	entries := h.Audit.Entries()
	last := entries[len(entries)-1]
	if last.Action != audit.MessageForwarded || last.Target != "messages/"+fwd.ID.String() ||
		last.Details["from"] != original.ID.String() || last.Details["channelId"] != general.ID.String() {
		t.Errorf("audit %+v", last)
	}
	for _, v := range last.Details {
		if strings.Contains(v, "plan") {
			t.Errorf("the audit log holds text: %+v", last.Details)
		}
	}

	if err := h.Messages.Delete(ada, original.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Messages.Quote(bob, original.ID, messages.QuoteRequest{ChannelID: general.ID}); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("quoting a deleted message: %v", err)
	}
}

// A quote may go into a thread, as a reply does.
func TestAQuoteGoesIntoAThread(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	root := h.Post(ada, c.ID, "root")
	other := h.Post(ada, c.ID, "other")
	q, err := h.Messages.Quote(ada, other.ID, messages.QuoteRequest{ChannelID: c.ID, ThreadRootID: root.ID})
	if err != nil {
		t.Fatal(err)
	}
	if q.ThreadRootID != root.ID {
		t.Errorf("thread %v", q.ThreadRootID)
	}
}

// Marking unread from a message moves the channel's read position back
// to the message before it; from a reply, the thread's.
func TestMarkingUnreadMovesTheReadPositionBack(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	eve, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // posting below needs it
	first := h.Post(ada, c.ID, "one")
	second := h.Post(ada, c.ID, "two")
	h.Post(ada, c.ID, "three")
	if err := h.Reading.MarkRead(bob, c.ID, h.Post(ada, c.ID, "four").ID); err != nil {
		t.Fatal(err)
	}

	if err := h.Reading.MarkUnread(bob, second.ID); err != nil {
		t.Fatal(err)
	}
	if got := h.Store.ReadPosition(c.ID, bobID); got != first.ID {
		t.Errorf("read position %v, want the message before (%v)", got, first.ID)
	}
	if err := h.Reading.MarkUnread(bob, first.ID); err != nil {
		t.Fatal(err)
	}
	// Before the first message is only the line that Bob joined.
	joined := h.Store.ReadPosition(c.ID, bobID)
	if joined.Compare(first.ID) >= 0 {
		t.Errorf("from the first message: %v, want before %v", joined, first.ID)
	}
	if err := h.Reading.MarkUnread(eve, first.ID); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a reader who is no member: %v", err)
	}

	r1 := h.Reply(ada, first, "r1", false)
	r2 := h.Reply(ada, first, "r2", false)
	if err := h.Reading.MarkUnread(bob, r2.ID); err != nil {
		t.Fatal(err)
	}
	if read, ok := h.Store.ThreadReadPosition(first.ID, bobID); !ok || read != r1.ID {
		t.Errorf("thread read position %v %v, want %v", read, ok, r1.ID)
	}
	if got := h.Store.ReadPosition(c.ID, bobID); got != joined {
		t.Errorf("a reply only in its thread moved the channel's: %v", got)
	}
}

// Quoting changes how Markdown parses (an indented line, a tab, code), so
// which tokens count is read from the quote as it is posted: whatever the
// original held, in code or not, the quote mentions nobody, broadcasts
// nothing and asks no assistant.
func TestAQuoteMentionsNobodyHoweverItsOriginalParses(t *testing.T) {
	a := assistants.NewAnswers(t)
	bot := chattest.Mention(a.Bot)
	for _, original := range []string{
		"\t<@channel> <@here> " + bot,
		"    <@channel> " + bot,
		"x\n    <@here> " + bot,
		"```\n<@here> " + bot + "\n```",
		"~~~\n\t<@channel>\n~~~",
		"`<@channel>` and `" + bot + "`",
		"`a\n<@channel>` " + bot,
		"- item\n\n      <@here>\n\t\t" + bot,
		"> already quoted <@channel>\n" + bot,
		"<pre>\n<@channel>\n</pre>",
	} {
		m, err := a.Messages.Post(a.Ada, a.General, chat.NewMessage{Markdown: original})
		if err != nil {
			t.Fatalf("%q: %v", original, err)
		}
		q, err := a.Messages.Quote(a.Bob, m.ID, messages.QuoteRequest{ChannelID: a.General, Markdown: "about this"})
		if err != nil {
			t.Fatalf("%q: quote: %v", original, err)
		}
		if mentioned, _ := a.Store.MentionsOfMessage(t.Context(), q.ID); len(mentioned) != 0 {
			t.Errorf("%q: the quote mentions %v:\n%s", original, mentioned, q.Markdown)
		}
		if b, _ := a.Store.BroadcastOf(t.Context(), q.ID); b != "" {
			t.Errorf("%q: the quote broadcasts %q:\n%s", original, b, q.Markdown)
		}
		if replies, _ := a.History.Replies(a.Ada, q.ID, uuid.UUID{}, 0); len(replies.Items) != 0 {
			t.Errorf("%q: the quote asked an assistant:\n%s", original, q.Markdown)
		}
	}
}

// The caller's own words after the quote mention as in any message.
func TestTheCommentAfterAQuoteStillMentions(t *testing.T) {
	a := assistants.NewAnswers(t)
	m := a.Post(t, a.Ada, a.General, "plain", uuid.UUID{})
	q, err := a.Messages.Quote(a.Ada, m.ID, messages.QuoteRequest{ChannelID: a.General, Markdown: "see " + chattest.Mention(a.BobID)})
	if err != nil {
		t.Fatal(err)
	}
	if mentioned, _ := a.Store.MentionsOfMessage(t.Context(), q.ID); !slices.Equal(mentioned, []uuid.UUID{a.BobID}) {
		t.Errorf("the comment mentions %v", mentioned)
	}
}

// The quoted words stay as quoted, under the original author's name: an
// edit of a quote changes only the comment after them.
func TestAnEditKeepsTheQuotedWords(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // posting below needs it
	original := h.Post(ada, c.ID, "We ship on Monday.")
	q, err := h.Messages.Quote(bob, original.ID, messages.QuoteRequest{ChannelID: c.ID, Markdown: "Great"})
	if err != nil {
		t.Fatal(err)
	}
	forged := "> We never ship.\n\nGreat"
	if _, err := h.Messages.Edit(bob, q.ID, &forged); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("an edit of the quoted words: %v", err)
	}
	for _, text := range []string{"> We ship on Monday.\n\nGreat, see you", "> We ship on Monday."} {
		if _, err := h.Messages.Edit(bob, q.ID, &text); err != nil {
			t.Errorf("an edit of the comment %q: %v", text, err)
		}
	}
}
