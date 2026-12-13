// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat_test

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

func TestAKeyLimitedToAChannelFindsNoOther(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	allowed := h.Channel(ada, "allowed", chat.KindPublic)
	other := h.Channel(ada, "other", chat.KindPublic)
	h.Channel(ada, "private", chat.KindPrivate)
	m := h.Post(ada, other.ID, "hello")
	key := chattest.LimitedKey(ada, allowed.ID)

	if _, err := h.Service.Channel(key, allowed.ID); err != nil {
		t.Errorf("the key's own channel: %v", err)
	}
	if _, err := h.Messages.Post(key, allowed.ID, chat.NewMessage{Markdown: "ok"}); err != nil {
		t.Errorf("posting into the key's channel: %v", err)
	}
	for name, err := range map[string]error{
		"channel":  second(h.Service.Channel(key, other.ID)),
		"messages": second(h.History.Messages(key, other.ID, uuid.UUID{}, 0)),
		"message":  second(h.Service.Message(key, m.ID)),
		"members":  second(h.Service.Members(key, other.ID)),
		"post":     second(h.Messages.Post(key, other.ID, chat.NewMessage{Markdown: "x"})),
		"delete":   h.Messages.Delete(key, m.ID),
		"read":     h.Reading.MarkRead(key, other.ID, m.ID),
	} {
		if !errors.Is(err, chat.ErrNotFound) {
			t.Errorf("%s in another channel: %v, want ErrNotFound", name, err)
		}
	}
	mine, _ := h.Channels.MyChannels(key, uuid.UUID{}, 0, nil)
	public, _ := h.Channels.Directory(key, channels.DirectoryQuery{})
	if len(mine.Items) != 1 || mine.Items[0].ID != allowed.ID || len(public.Items) != 1 || public.Items[0].ID != allowed.ID {
		t.Errorf("listings show %+v and %+v, want only the key's channel", mine.Items, public.Items)
	}
	// A key that names a private channel its account is not in lists it
	// no more than the account would.
	bob, _ := h.Member()
	secret := h.Channel(bob, "secret", chat.KindPrivate)
	for _, typ := range []channels.DirectoryType{channels.TypeAll, channels.TypePrivate, channels.TypeArchived} {
		listed, err := h.Channels.Directory(chattest.LimitedKey(ada, allowed.ID, secret.ID), channels.DirectoryQuery{Type: typ})
		if err != nil || slices.ContainsFunc(listed.Items, func(c channels.ListedChannel) bool { return c.ID == secret.ID }) {
			t.Errorf("a key naming another's private channel lists %+v, %v", listed.Items, err)
		}
	}
}

func TestAKeyLimitedToChannelsCreatesNoConversation(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	_, bob := h.Member()
	allowed := h.Channel(ada, "allowed", chat.KindPublic)
	key := chattest.LimitedKey(ada, allowed.ID)
	if _, err := h.Channels.CreateChannel(key, channels.NewChannel{Name: "new", Kind: chat.KindPublic}); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("creating a channel: %v, want ErrForbidden", err)
	}
	if _, err := h.Channels.OpenDirect(key, []uuid.UUID{bob}); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("opening a new direct conversation: %v, want ErrForbidden", err)
	}
	direct, err := h.Channels.OpenDirect(ada, []uuid.UUID{bob})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Channels.OpenDirect(chattest.LimitedKey(ada, direct.ID), []uuid.UUID{bob}); err != nil {
		t.Errorf("opening the direct conversation the key reaches: %v", err)
	}
}

func second[T any](_ T, err error) error { return err }

// readableBy keeps the caller's conversations another account reads too:
// the keys form offers a service account only those.
func TestMyChannelsReadableByAnotherAccount(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	_, robot := h.Member()
	public := h.Channel(ada, "public", chat.KindPublic)
	shared := h.Channel(ada, "shared", chat.KindPrivate)
	h.Channel(ada, "secret", chat.KindPrivate)
	if _, err := h.Channels.AddMember(ada, shared.ID, robot); err != nil {
		t.Fatal(err)
	}
	page, err := h.Channels.MyChannels(ada, uuid.UUID{}, 0, &robot)
	if err != nil {
		t.Fatal(err)
	}
	var got []uuid.UUID
	for _, c := range page.Items {
		got = append(got, c.ID)
	}
	if want := []uuid.UUID{public.ID, shared.ID}; !slices.Equal(got, want) {
		t.Errorf("readable by the robot: %v, want %v", got, want)
	}
}

// A limited key lists threads and shared channels only within its reach.
func TestAKeyLimitedToAChannelListsThreadsAndSharedChannelsThere(t *testing.T) {
	h := chattest.NewStack(t)
	ada, _ := h.Member()
	_, bob := h.Member()
	allowed := h.Channel(ada, "allowed", chat.KindPublic)
	other := h.Channel(ada, "other", chat.KindPublic)
	for _, c := range []chat.ChannelView{allowed, other} {
		if _, err := h.Channels.AddMember(ada, c.ID, bob); err != nil {
			t.Fatal(err)
		}
		h.Reply(ada, h.Post(ada, c.ID, "root"), "reply", false)
	}
	key := chattest.LimitedKey(ada, allowed.ID)
	threads, err := h.Reading.MyThreads(key, uuid.UUID{}, 0, false)
	if err != nil || len(threads.Items) != 1 || threads.Items[0].Root.ChannelID != allowed.ID {
		t.Errorf("threads through the key: %+v, %v", threads.Items, err)
	}
	shared, err := h.Channels.SharedChannels(key, bob, uuid.UUID{}, 0)
	if err != nil || len(shared.Items) != 1 || shared.Items[0].ID != allowed.ID {
		t.Errorf("shared channels through the key: %+v, %v", shared.Items, err)
	}
}
