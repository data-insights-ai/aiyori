// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package channels_test

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

func TestChannelNamesAreNormalizedAndUnique(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	c := h.Channel(ada, " #Backend ", chat.KindPublic)
	if c.Name != "backend" || c.Role != chat.RoleOwner {
		t.Errorf("created %+v", c)
	}
	if _, err := h.Channels.CreateChannel(ada, channels.NewChannel{Name: "backend", Kind: chat.KindPrivate}); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("taken name: %v", err)
	}
	for _, bad := range []string{"", "-x", "with space", "ümlaut", string(make([]byte, 81))} {
		if _, err := h.Channels.CreateChannel(ada, channels.NewChannel{Name: bad, Kind: chat.KindPublic}); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("name %q: %v", bad, err)
		}
	}
	if _, err := h.Channels.CreateChannel(ada, channels.NewChannel{Name: "x", Kind: chat.KindDirect}); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("kind direct: %v", err)
	}
}

func TestAPrivateChannelIsInvisibleToOutsiders(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	eve, _ := h.Member()
	secret := h.Channel(ada, "hr", chat.KindPrivate)
	if _, err := h.Service.Channel(eve, secret.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("outsider reads a private channel: %v, want chat.ErrNotFound", err)
	}
	if _, err := h.Channels.Join(eve, secret.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("outsider joins a private channel: %v", err)
	}
	if _, err := h.History.Messages(eve, secret.ID, uuid.UUID{}, 0); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("outsider lists messages: %v", err)
	}
	if page, _ := h.Channels.Directory(eve, channels.DirectoryQuery{}); len(page.Items) != 0 {
		t.Errorf("another's private channel in the directory: %+v", page.Items)
	}
}

func TestPublicChannelsAreReadableAndJoinable(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	general := h.Channel(ada, "general", chat.KindPublic)
	h.Post(ada, general.ID, "hello")
	if page, err := h.History.Messages(bob, general.ID, uuid.UUID{}, 0); err != nil || len(page.Items) != 1 {
		t.Errorf("a non-member reads a public channel: %d, %v", len(page.Items), err)
	}
	if _, err := h.Messages.Post(bob, general.ID, chat.NewMessage{Markdown: "hi"}); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a non-member posts: %v", err)
	}
	joined, err := h.Channels.Join(bob, general.ID)
	if err != nil || joined.Role != chat.RoleMember {
		t.Fatalf("join: %+v, %v", joined, err)
	}
	h.Post(bob, general.ID, "hi")
	mine, _ := h.Channels.MyChannels(bob, uuid.UUID{}, 0, nil)
	if len(mine.Items) != 1 || mine.Items[0].Role != chat.RoleMember {
		t.Errorf("my channels: %+v", mine.Items)
	}
}

func TestOwnersAndAdminsManageAChannel(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	admin, _ := h.Person(identity.RoleAdmin)
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // checked by the next call
	topic := "Everything else"
	if _, err := h.Channels.UpdateChannel(bob, c.ID, channels.ChannelChange{Topic: &topic}); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a member changes the topic: %v", err)
	}
	if got, err := h.Channels.UpdateChannel(ada, c.ID, channels.ChannelChange{Topic: &topic}); err != nil || got.Topic != topic {
		t.Errorf("owner sets the topic: %+v, %v", got, err)
	}
	archived := true
	if got, err := h.Channels.UpdateChannel(admin, c.ID, channels.ChannelChange{Archived: &archived}); err != nil || !got.Archived() {
		t.Fatalf("admin archives: %+v, %v", got, err)
	}
	if _, err := h.Messages.Post(ada, c.ID, chat.NewMessage{Markdown: "late"}); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("post to an archived channel: %v", err)
	}
	if page, _ := h.Channels.Directory(bob, channels.DirectoryQuery{}); len(page.Items) != 0 {
		t.Errorf("an archived channel among the open ones")
	}
}

func TestDirectConversationsAreFoundAgain(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	bob, bobID := h.Member()
	first, err := h.Channels.OpenDirect(ada, []uuid.UUID{bobID})
	if err != nil {
		t.Fatal(err)
	}
	again, err := h.Channels.OpenDirect(bob, []uuid.UUID{adaID, adaID})
	if err != nil || again.ID != first.ID {
		t.Errorf("bob opens the same conversation: %v, %v", again.ID, err)
	}
	found, err := h.Channels.FindDirect(bob, []uuid.UUID{adaID})
	if err != nil || found.ID != first.ID {
		t.Errorf("bob finds it: %v, %v", found.ID, err)
	}
	_, eveID := h.Member()
	if _, err := h.Channels.FindDirect(ada, []uuid.UUID{eveID}); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("one nobody opened: %v", err)
	}
	if _, err := h.Channels.OpenDirect(ada, nil); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("alone: %v", err)
	}
	if _, err := h.Channels.OpenDirect(ada, []uuid.UUID{uuid.NewV7()}); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("unknown account: %v", err)
	}
	name := "x"
	if _, err := h.Channels.UpdateChannel(ada, first.ID, channels.ChannelChange{Name: &name}); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("rename a direct conversation: %v", err)
	}
	if _, err := h.Channels.AddMember(ada, first.ID, uuid.NewV7()); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("add to a direct conversation: %v", err)
	}
}

func TestPagesFollowTheCursor(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	for _, name := range []string{"a", "b", "c"} {
		h.Channel(ada, name, chat.KindPublic)
	}
	first, _ := h.Channels.MyChannels(ada, uuid.UUID{}, 2, nil)
	if len(first.Items) != 2 || first.Next == (uuid.UUID{}) {
		t.Fatalf("first page: %d items, next %v", len(first.Items), first.Next)
	}
	second, _ := h.Channels.MyChannels(ada, first.Next, 2, nil)
	if len(second.Items) != 1 || second.Next != (uuid.UUID{}) || second.Items[0].Name != "c" {
		t.Errorf("second page: %+v, next %v", second.Items, second.Next)
	}
}

// Naming only oneself opens the notes to self: a direct conversation of
// one, found again, whose own messages are read and mention nobody.
func TestNotesToSelfAreADirectConversationOfOne(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	notes, err := h.Channels.OpenDirect(ada, []uuid.UUID{adaID})
	if err != nil {
		t.Fatal(err)
	}
	if notes.Kind != chat.KindDirect || !slices.Equal(notes.DirectMembers(), []uuid.UUID{adaID}) {
		t.Errorf("notes %+v", notes)
	}
	if again, err := h.Channels.OpenDirect(ada, []uuid.UUID{adaID, adaID}); err != nil || again.ID != notes.ID {
		t.Errorf("found again: %v, %v", again.ID, err)
	}
	h.Post(ada, notes.ID, "remember "+chattest.Mention(adaID))
	mine, err := h.Channels.MyChannels(ada, uuid.UUID{}, 0, nil)
	if err != nil || len(mine.Items) != 1 || mine.Items[0].Unread || mine.Items[0].Mentions != 0 {
		t.Errorf("own notes unread: %+v, %v", mine.Items, err)
	}
}

// A log pages newest first from the cursor, 50 by default, and names the
// next page only while one follows.
func TestPaginateReadsOneMoreToFindTheNextPage(t *testing.T) {
	ids := []uuid.UUID{uuid.NewV7(), uuid.NewV7(), uuid.NewV7()}
	var asked []int
	read := func(before uuid.UUID, n int) ([]uuid.UUID, error) {
		asked = append(asked, n)
		if before != uuid.Max() {
			return ids[2:], nil
		}
		return ids[:min(n, len(ids))], nil
	}
	self := func(id uuid.UUID) uuid.UUID { return id }
	first, err := chat.Paginate(uuid.UUID{}, 2, read, self)
	if err != nil || len(first.Items) != 2 || first.Next != ids[1] {
		t.Fatalf("first %+v, %v", first, err)
	}
	last, err := chat.Paginate(first.Next, 2, read, self)
	if err != nil || len(last.Items) != 1 || last.Next != (uuid.UUID{}) {
		t.Errorf("last %+v, %v", last, err)
	}
	if _, _ = chat.Paginate(uuid.UUID{}, 0, read, self); !slices.Equal(asked, []int{3, 3, 51}) {
		t.Errorf("asked %v", asked)
	}
}
