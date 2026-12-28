// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package messages_test

import (
	"errors"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

func TestMessagesAreListedNewestFirst(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	for _, text := range []string{"one", "two", "three"} {
		h.Post(ada, c.ID, text)
	}
	page, err := h.History.Messages(ada, c.ID, uuid.UUID{}, 2)
	if err != nil || len(page.Items) != 2 || page.Items[0].Markdown != "three" || page.Items[1].Markdown != "two" {
		t.Fatalf("first page: %+v, %v", page.Items, err)
	}
	older, _ := h.History.Messages(ada, c.ID, page.Next, 2)
	if len(older.Items) != 1 || older.Items[0].Markdown != "one" || older.Next != (uuid.UUID{}) {
		t.Errorf("older page: %+v", older.Items)
	}
}

func TestMessageTextIsChecked(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	for _, bad := range []string{"", "  \n\t", strings.Repeat("x", 40001), "\xff"} {
		if _, err := h.Messages.Post(ada, c.ID, chat.NewMessage{Markdown: bad}); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("text of %d bytes: %v", len(bad), err)
		}
	}
	if m := h.Post(ada, c.ID, "**bold**  \n"); m.Markdown != "**bold**" {
		t.Errorf("trailing space kept: %q", m.Markdown)
	}
}

// The text is stored as written: line breaks and empty lines inside it stay,
// for the web app to show them (web/src/features/chat/markdown/lines.ts).
func TestMessageTextKeepsItsLines(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	for _, text := range []string{"a\nb", "a\n\n\nb", "a  \nb"} {
		posted := h.Post(ada, c.ID, text)
		page, _ := h.History.Messages(ada, c.ID, uuid.UUID{}, 1)
		if posted.Markdown != text || len(page.Items) != 1 || page.Items[0].Markdown != text {
			t.Errorf("%q stored as %q, read as %+v", text, posted.Markdown, page.Items)
		}
	}
}

func TestAnEditKeepsTheHistory(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // the edit below fails otherwise
	m := h.Post(ada, c.ID, "first draft")
	if _, err := h.Messages.Edit(bob, m.ID, new("mine now")); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("someone else edits: %v", err)
	}
	h.Now = h.Now.Add(time.Minute)
	edited, err := h.Messages.Edit(ada, m.ID, new("final draft"))
	if err != nil || edited.Markdown != "final draft" || edited.EditedAt == nil {
		t.Fatalf("edit: %+v, %v", edited, err)
	}
	history, _ := h.History.History(bob, m.ID)
	if len(history) != 2 || history[0].Markdown != "first draft" || history[1].Number != 2 {
		t.Errorf("history: %+v", history)
	}
	page, _ := h.History.Messages(bob, c.ID, uuid.UUID{}, 0)
	if page.Items[0].Markdown != "final draft" {
		t.Errorf("listed text: %q", page.Items[0].Markdown)
	}
}

func TestDeletingRemovesEveryVersion(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	admin, _ := h.Person(identity.RoleAdmin)
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // posts below fail otherwise
	mine := h.Post(bob, c.ID, "oops")
	h.Messages.Edit(bob, mine.ID, new("oops, again")) //nolint:errcheck // history checked below
	other := h.Post(ada, c.ID, "keep")
	if err := h.Messages.Delete(bob, other.ID); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a member deletes someone else's: %v", err)
	}
	if err := h.Messages.Delete(bob, mine.ID); err != nil {
		t.Fatal(err)
	}
	if history, _ := h.History.History(ada, mine.ID); len(history) != 0 {
		t.Errorf("text left after delete: %+v", history)
	}
	page, _ := h.History.Messages(ada, c.ID, uuid.UUID{}, 0)
	if !page.Items[1].Deleted() || page.Items[1].Markdown != "" {
		t.Errorf("deleted message listed as %+v", page.Items[1])
	}
	if _, err := h.Messages.Edit(bob, mine.ID, new("back")); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("edit after delete: %v", err)
	}
	if err := h.Messages.Delete(ada, other.ID); err != nil {
		t.Errorf("the author deletes: %v", err)
	}
	third := h.Post(bob, c.ID, "moderate me")
	if err := h.Messages.Delete(admin, third.ID); err != nil {
		t.Errorf("an admin deletes: %v", err)
	}
}

// What the statistics count is one hint per change, on the admins' topic: the
// relay tells each admin after the commit, so a post does not
// ask identity for them while its transaction holds a connection.
func TestWhatTheStatisticsCountIsOneHintForTheRelay(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	h.Person(identity.RoleAdmin)
	c := h.Channel(ada, "general", chat.KindPublic)
	// Events drains, so each count is of the step since the last.
	statistics := func() int {
		n := 0
		for _, e := range h.Store.Events() {
			if e.Type == chat.StatisticsChanged {
				if e.Topic != identity.AdminsTopic || e.ChannelID != (uuid.UUID{}) {
					t.Errorf("statistics event %+v", e)
				}
				n++
			}
		}
		return n
	}
	if statistics() != 0 {
		t.Fatal("creating a channel counted")
	}
	m := h.Post(ada, c.ID, "hello")
	if statistics() != 1 {
		t.Fatalf("a post hinted %d times", statistics())
	}
	if _, err := h.Messages.Edit(ada, m.ID, new("hi")); err != nil || statistics() != 0 {
		t.Errorf("an edit counted: %v", err)
	}
	if err := h.Messages.Delete(ada, m.ID); err != nil || statistics() != 1 {
		t.Errorf("a delete did not count: %v", err)
	}
}

func TestTheBodyReaderStaysInsideOneChannel(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	open := h.Channel(ada, "open", chat.KindPublic)
	hr := h.Channel(ada, "hr", chat.KindPrivate)
	visible := h.Post(ada, open.ID, "fine")
	hidden := h.Post(ada, hr.ID, "salaries")
	bodies, err := h.Service.Bodies(t.Context(), open.ID, []uuid.UUID{visible.ID, hidden.ID})
	if err != nil || len(bodies) != 1 || bodies[visible.ID] != "fine" {
		t.Errorf("bodies: %v, %v", bodies, err)
	}
	h.Store.SetEncrypted(hr.ID)
	if _, err := h.Service.Bodies(t.Context(), hr.ID, []uuid.UUID{hidden.ID}); !errors.Is(err, chat.ErrEncrypted) {
		t.Errorf("encrypted channel: %v", err)
	}
	if page, _ := h.History.Messages(ada, hr.ID, uuid.UUID{}, 0); page.Items[0].Markdown != "" {
		t.Errorf("the API served text of an encrypted channel")
	}
	if _, err := h.History.History(ada, hidden.ID); !errors.Is(err, chat.ErrEncrypted) {
		t.Errorf("history of an encrypted channel: %v", err)
	}
	if _, err := h.Messages.Post(ada, hr.ID, chat.NewMessage{Markdown: "plain"}); !errors.Is(err, chat.ErrEncrypted) {
		t.Errorf("plain text posted to an encrypted channel: %v", err)
	}
	if _, err := h.Messages.Edit(ada, hidden.ID, new("plain")); !errors.Is(err, chat.ErrEncrypted) {
		t.Errorf("plain text edited into an encrypted channel: %v", err)
	}
}

func TestEverythingNeedsACaller(t *testing.T) {
	h := chattest.NewStack(t)
	if _, err := h.Channels.MyChannels(t.Context(), uuid.UUID{}, 0, nil); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("anonymous: %v", err)
	}
}

func TestADeletedMessageHasNoHistory(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	m := h.Post(ada, c.ID, "oops")
	if err := h.Messages.Delete(ada, m.ID); err != nil {
		t.Fatal(err)
	}
	if err := h.Messages.Delete(ada, m.ID); err != nil {
		t.Errorf("deleting twice: %v", err)
	}
	history, err := h.History.History(ada, m.ID)
	if err != nil || len(history) != 0 {
		t.Errorf("history of a deleted message: %+v, %v", history, err)
	}
}

func TestLeavingEndsEditingButNotDeleting(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // the post below fails otherwise
	first := h.Post(bob, c.ID, "one")
	second := h.Post(bob, c.ID, "two")
	if err := h.Channels.RemoveMember(bob, c.ID, bobID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Messages.Edit(bob, first.ID, new("changed")); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("edit after leaving: %v", err)
	}
	if err := h.Messages.Delete(bob, second.ID); err != nil {
		t.Errorf("delete own message after leaving: %v", err)
	}
}

func TestANarrowKeyOfAnAdminHasNoAdminRights(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	adminID := uuid.NewV7()
	h.Accounts[adminID] = true
	viaKey := identity.WithPrincipal(t.Context(), identity.Principal{
		UserID: adminID, Role: identity.RoleAdmin, KeyID: uuid.NewV7(), Scopes: []string{identity.ScopeChatRead, identity.ScopeChatWrite},
	})
	c := h.Channel(ada, "general", chat.KindPublic)
	m := h.Post(ada, c.ID, "keep")
	archived := true
	if _, err := h.Channels.UpdateChannel(viaKey, c.ID, channels.ChannelChange{Archived: &archived}); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("archive with a chat-only key of an admin: %v", err)
	}
	if err := h.Messages.Delete(viaKey, m.ID); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("moderate with a chat-only key of an admin: %v", err)
	}
	key := identity.Principal{
		UserID: adminID, Role: identity.RoleAdmin, KeyID: uuid.NewV7(), Scopes: []string{identity.ScopeChatWrite, identity.ScopeChatAdminWrite},
	}
	// The area and level are the operation's: deleting a message is a
	// chat change.
	for _, other := range []string{identity.ScopeChatRead, identity.ScopeIdentityWrite, ""} {
		if err := h.Messages.Delete(identity.WithPrincipal(t.Context(), key.ForOperation(other)), m.ID); !errors.Is(err, chat.ErrForbidden) {
			t.Errorf("moderate in %q with chat:admin-write: %v", other, err)
		}
	}
	if err := h.Messages.Delete(identity.WithPrincipal(t.Context(), key.ForOperation(identity.ScopeChatWrite)), m.ID); err != nil {
		t.Errorf("moderate with an admin-scoped key: %v", err)
	}
}

func TestAPresetIDPostsOnce(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	id := uuid.NewV7()
	first, err := h.Messages.Post(ada, c.ID, chat.NewMessage{ID: id, Markdown: "once"})
	if err != nil || first.ID != id {
		t.Fatalf("post: %+v, %v", first, err)
	}
	again, err := h.Messages.Post(ada, c.ID, chat.NewMessage{ID: id, Markdown: "once"})
	if err != nil || again.ID != id {
		t.Fatalf("retry: %+v, %v", again, err)
	}
	if page, _ := h.History.Messages(ada, c.ID, uuid.UUID{}, 10); len(page.Items) != 1 {
		t.Errorf("posted %d times", len(page.Items))
	}
	secret := h.Channel(ada, "secret", chat.KindPrivate)
	if _, err := h.Messages.Post(bob, secret.ID, chat.NewMessage{ID: id, Markdown: "mine"}); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("a taken id in a channel the caller may not read: %v", err)
	}
	h.Channels.Join(bob, c.ID) //nolint:errcheck // the check below fails otherwise
	if _, err := h.Messages.Post(bob, c.ID, chat.NewMessage{ID: id, Markdown: "mine"}); !errors.Is(err, chat.ErrIDTaken) {
		t.Errorf("someone else's id: %v", err)
	}
}

func TestCanPostChecksWhatPostChecks(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	root := h.Post(ada, c.ID, "root")
	reply := h.Reply(ada, root, "reply", false)
	if err := h.Messages.CanPost(ada, c.ID, chat.NewMessage{}); err != nil {
		t.Errorf("member: %v", err)
	}
	if err := h.Messages.CanPost(ada, c.ID, chat.NewMessage{ThreadRootID: root.ID}); err != nil {
		t.Errorf("thread: %v", err)
	}
	if err := h.Messages.CanPost(ada, c.ID, chat.NewMessage{ThreadRootID: reply.ID}); !errors.Is(err, chat.ErrNoThread) || !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("a reply as root: %v", err)
	}
	// Whoever may not post hears that, not that the thread is gone.
	if err := h.Messages.CanPost(bob, c.ID, chat.NewMessage{ThreadRootID: uuid.NewV7()}); !errors.Is(err, chat.ErrForbidden) || errors.Is(err, chat.ErrNoThread) {
		t.Errorf("not a member, of a thread that is gone: %v", err)
	}
	if err := h.Messages.CanPost(bob, c.ID, chat.NewMessage{}); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("not a member: %v", err)
	}
	private := h.Channel(ada, "secret", chat.KindPrivate)
	if err := h.Messages.CanPost(bob, private.ID, chat.NewMessage{}); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("private: %v", err)
	}
}

// Web push asks when a message was posted, to drop a push that waited
// too long, its priority, and who wrote it, to name them; a message that
// is gone is not found.
func TestPostedIsWhenTheMessageWasPosted(t *testing.T) {
	h := chattest.NewStack(t)
	ada, adaID := h.Member()
	m := h.Post(ada, h.Channel(ada, "general", chat.KindPublic).ID, "hello")
	news, err := h.Messages.Posted(t.Context(), m.ID)
	if err != nil || !news.At.Equal(m.CreatedAt) || news.Priority != "" || news.AuthorID != adaID {
		t.Errorf("posted %+v, %v; want at %v by %v", news, err, m.CreatedAt, adaID)
	}
	if _, err := h.Messages.Posted(t.Context(), uuid.NewV7()); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("no message: %v", err)
	}
}

// Web push asks whether a member read a message before it pushes it to
// their other devices: unread until their read position reaches it, in
// the channel or for a reply in its thread, and never for someone who is
// no member.
func TestUnreadFollowsTheReadPosition(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	_, eveID := h.Member()
	general := h.Channel(ada, "general", chat.KindPublic)
	if _, err := h.Channels.Join(bob, general.ID); err != nil {
		t.Fatal(err)
	}
	m := h.Post(ada, general.ID, "hello")
	if unread, err := h.Messages.Unread(t.Context(), bobID, general.ID, uuid.UUID{}, m.ID); err != nil || !unread {
		t.Errorf("before reading: %v, %v", unread, err)
	}
	if err := h.Reading.MarkRead(bob, general.ID, m.ID); err != nil {
		t.Fatal(err)
	}
	if unread, err := h.Messages.Unread(t.Context(), bobID, general.ID, uuid.UUID{}, m.ID); err != nil || unread {
		t.Errorf("after reading: %v, %v", unread, err)
	}
	if unread, err := h.Messages.Unread(t.Context(), eveID, general.ID, uuid.UUID{}, m.ID); err != nil || unread {
		t.Errorf("for someone who is no member: %v, %v", unread, err)
	}
	if _, err := h.Messages.Post(bob, general.ID, chat.NewMessage{Markdown: "me too", ThreadRootID: m.ID}); err != nil {
		t.Fatal(err)
	}
	reply, err := h.Messages.Post(ada, general.ID, chat.NewMessage{Markdown: "hi", ThreadRootID: m.ID})
	if err != nil {
		t.Fatal(err)
	}
	if unread, err := h.Messages.Unread(t.Context(), bobID, general.ID, m.ID, reply.ID); err != nil || !unread {
		t.Errorf("a reply before reading its thread: %v, %v", unread, err)
	}
	if err := h.Reading.MarkThreadRead(bob, m.ID, reply.ID); err != nil {
		t.Fatal(err)
	}
	if unread, err := h.Messages.Unread(t.Context(), bobID, general.ID, m.ID, reply.ID); err != nil || unread {
		t.Errorf("a reply after reading its thread: %v, %v", unread, err)
	}
}

// Notify asks whether people read a message in a conversation or a
// thread, so that a notification about a message one read already starts
// read.
func TestReadStatesFollowTheReadPositionOfTheChannelOrThread(t *testing.T) {
	h := chattest.NewStack(t)
	ada, adaID := h.Member()
	bob, bobID := h.Member()
	general := h.Channel(ada, "general", chat.KindPublic)
	if _, err := h.Channels.Join(bob, general.ID); err != nil {
		t.Fatal(err)
	}
	root := h.Post(ada, general.ID, "hello")
	if err := h.Reading.MarkRead(bob, general.ID, root.ID); err != nil {
		t.Fatal(err)
	}
	read, err := h.Service.ReadStates(t.Context(), general.ID, uuid.UUID{}, root.ID, []uuid.UUID{adaID, bobID})
	if err != nil || !read[bobID] {
		t.Errorf("channel: %v, %v", read, err)
	}
	reply, err := h.Messages.Post(bob, general.ID, chat.NewMessage{Markdown: "hi", ThreadRootID: root.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Reading.MarkThreadRead(ada, root.ID, reply.ID); err != nil {
		t.Fatal(err)
	}
	if read, err := h.Service.ReadStates(t.Context(), general.ID, root.ID, reply.ID, []uuid.UUID{adaID}); err != nil || !read[adaID] {
		t.Errorf("thread: %v, %v", read, err)
	}
}
