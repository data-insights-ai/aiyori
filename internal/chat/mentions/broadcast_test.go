// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mentions_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/messages"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// limit is a workspace whose members notify channels of up to n members.
func limit(n int) chat.Option {
	return chat.WithWorkspace(chattest.OpenWorkspace(n))
}

func newBroadcastHarness(t *testing.T, opts ...chat.Option) *chattest.Stack {
	h := chattest.NewStack(t)
	h.Service = chat.NewService(h.Store, h.Accounts, h.Blobs, append(opts, chat.WithClock(func() time.Time { return h.Now }))...)
	h.Channels = channels.New(h.Service, h.Store)
	h.Messages = messages.New(h.Service, h.Store)
	return h
}

func TestChannelMentionsEveryMemberButTheAuthor(t *testing.T) {
	h := newBroadcastHarness(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	carla, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID)   //nolint:errcheck // the counts below need it
	h.Channels.Join(carla, c.ID) //nolint:errcheck // the counts below need it
	h.Store.Events()
	h.Post(bob, c.ID, "lunch <@channel>, and <@here> too")
	got := chattest.Topics(h.Store.Events())
	if !slices.Equal(got, []string{"message.posted " + chat.ChannelTopic(c.ID), "statistics.changed " + identity.AdminsTopic}) {
		t.Errorf("events %v: the members hear of it on the channel, one event", got)
	}
	for who, want := range map[string]int{"ada": 1, "carla": 1, "bob, the author": 0} {
		ctx := map[string]context.Context{"ada": ada, "carla": carla, "bob, the author": bob}[who]
		if got := mentionsOf(t, h, ctx); got != want {
			t.Errorf("%s: %d mentions, want %d", who, got, want)
		}
	}
}

// Members may notify a small channel; a larger one only its owners and
// admins. A refused broadcast refuses the message.
func TestNotifyingAWholeChannelFollowsTheSettings(t *testing.T) {
	h := newBroadcastHarness(t, limit(2))
	ada, _ := h.Member()
	bob, _ := h.Member()
	carla, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // the posts below need it
	if v, _ := h.Service.Channel(bob, c.ID); !v.NotifyAll {
		t.Error("a member of a channel of two may not notify it")
	}
	h.Channels.Join(carla, c.ID) //nolint:errcheck // the posts below need it
	if v, _ := h.Service.Channel(bob, c.ID); v.NotifyAll {
		t.Error("a member of a channel of three may notify it")
	}
	h.Store.Events()
	_, err := h.Messages.Post(bob, c.ID, chat.NewMessage{Markdown: "hey <@here>"})
	if !errors.Is(err, chat.ErrNotifyAllRefused) || !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a member notified a channel of three: %v", err)
	}
	// What keeps text to post later checks it as Post does.
	if err := h.Messages.CanPost(bob, c.ID, chat.NewMessage{Markdown: "hey <@here>"}); !errors.Is(err, chat.ErrNotifyAllRefused) {
		t.Errorf("CanPost: %v", err)
	}
	if err := h.Messages.CanPost(bob, c.ID, chat.NewMessage{Markdown: "hey"}); err != nil {
		t.Errorf("CanPost of a plain text: %v", err)
	}
	if got := h.Store.Events(); len(got) != 0 {
		t.Errorf("a refused message was posted: %v", chattest.Topics(got))
	}
	if got := mentionsOf(t, h, carla); got != 0 {
		t.Errorf("carla has %d mentions", got)
	}
	m := h.Post(ada, c.ID, "owner: <@channel>")
	if got := mentionsOf(t, h, carla); got != 1 {
		t.Errorf("the owner's broadcast: carla has %d mentions", got)
	}
	if _, err := h.Messages.Edit(ada, m.ID, new("owner, plain")); err != nil {
		t.Fatal(err)
	}
	if got := mentionsOf(t, h, carla); got != 0 {
		t.Errorf("an edit without the broadcast: carla has %d mentions", got)
	}
}

// With presence tracked, @here is a mention of each member online, told on
// their own topic: not of one who is away, nor of one who is offline.
func TestHereReachesWhoIsOnlineOnceThatIsKnown(t *testing.T) {
	h := chattest.NewStack(t)
	presences := presence.New(h.Service, h.Store, presence.WithLive(h.Presence, h.Live))
	h.Service.SetPresence(presences)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	carla, carlaID := h.Member()
	devika, _ := h.Member()
	carlaTab := presence.Connection{UserID: carlaID, ID: "carla"}
	if err := presences.Connected(t.Context(), carlaTab); err != nil {
		t.Fatal(err)
	}
	h.Now = h.Now.Add(5 * time.Minute)
	// The api renews carla's connection; idle for five minutes, she is away.
	if err := presences.KeepPresence(t.Context(), []presence.Connection{carlaTab}); err != nil {
		t.Fatal(err)
	}
	if err := presences.Connected(t.Context(), presence.Connection{UserID: bobID, ID: "bob"}); err != nil {
		t.Fatal(err)
	}
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID)    //nolint:errcheck // the counts below need it
	h.Channels.Join(carla, c.ID)  //nolint:errcheck // the counts below need it
	h.Channels.Join(devika, c.ID) //nolint:errcheck // the counts below need it
	h.Store.Events()
	h.Post(ada, c.ID, "<@here> standup")
	if got := chattest.Topics(h.Store.Events()); !slices.Contains(got, "mention.added "+chat.UserTopic(bobID)) || len(got) != 3 {
		t.Errorf("events %v: only bob, online, is told", got)
	}
	if got := [3]int{mentionsOf(t, h, bob), mentionsOf(t, h, carla), mentionsOf(t, h, devika)}; got != [3]int{1, 0, 0} {
		t.Errorf("mentions of bob (online), carla (away) and devika (offline): %v", got)
	}
}

// A channel that grew past the limit keeps a member's older broadcast
// editable; only an edit that reaches further is checked.
func TestAnEditChecksOnlyTheBroadcastItAdds(t *testing.T) {
	h := newBroadcastHarness(t, limit(2))
	ada, _ := h.Member()
	bob, _ := h.Member()
	carla, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // the posts below need it
	here := h.Post(bob, c.ID, "hey <@here>")
	plain := h.Post(bob, c.ID, "hey")
	h.Channels.Join(carla, c.ID) //nolint:errcheck // three members now, past the limit
	if _, err := h.Messages.Edit(bob, here.ID, new("hey all <@here>")); err != nil {
		t.Errorf("bob edited his own <@here>: %v", err)
	}
	for id, text := range map[uuid.UUID]string{here.ID: "hey all <@channel>", plain.ID: "hey <@here>"} {
		if _, err := h.Messages.Edit(bob, id, new(text)); !errors.Is(err, chat.ErrNotifyAllRefused) {
			t.Errorf("bob widened a message to %q: %v", text, err)
		}
	}
}

// With presence known <@here> is stored as person mentions, not as a
// broadcast; an edit that keeps it in a channel grown past the limit is
// still no new broadcast.
func TestAnEditKeepsHereOnceItWasResolvedToPeople(t *testing.T) {
	h := chattest.NewStack(t)
	h.Service = chat.NewService(h.Store, h.Accounts, h.Blobs, limit(2), chat.WithClock(func() time.Time { return h.Now }))
	h.Channels = channels.New(h.Service, h.Store)
	h.Messages = messages.New(h.Service, h.Store)
	h.Service.SetPresence(presence.New(h.Service, h.Store, presence.WithLive(h.Presence, h.Live)))
	ada, _ := h.Member()
	bob, _ := h.Member()
	carla, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // the post below needs it
	here := h.Post(bob, c.ID, "hey <@here>")
	if b, err := h.Store.BroadcastOf(t.Context(), here.ID); err != nil || b != "" {
		t.Fatalf("stored broadcast %q, %v; want none with presence known", b, err)
	}
	h.Channels.Join(carla, c.ID) //nolint:errcheck // three members now, past the limit
	if _, err := h.Messages.Edit(bob, here.ID, new("hey all <@here>")); err != nil {
		t.Errorf("bob edited his own <@here>: %v", err)
	}
	if _, err := h.Messages.Edit(bob, here.ID, new("hey all <@channel>")); !errors.Is(err, chat.ErrNotifyAllRefused) {
		t.Errorf("bob widened it to <@channel>: %v", err)
	}
}

// A mention of the whole channel counts apart from a personal one, so the
// web app alerts for it without a notification; a message that mentions
// the reader as well counts once, as personal.
func TestBroadcastsCountApartFromPersonalMentions(t *testing.T) {
	h := chattest.NewStack(t)
	ada, adaID := h.Member()
	bob, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	if _, err := h.Channels.Join(bob, c.ID); err != nil {
		t.Fatal(err)
	}
	h.Post(bob, c.ID, "<@channel> standup")
	h.Post(bob, c.ID, "<@here> and "+chattest.Mention(adaID))
	h.Post(bob, c.ID, chattest.Mention(adaID)+" alone")
	page, err := h.Channels.MyChannels(ada, uuid.UUID{}, 0, nil)
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("my channels: %v", err)
	}
	if got := [2]int{page.Items[0].Mentions, page.Items[0].Broadcasts}; got != [2]int{2, 1} {
		t.Errorf("mentions, broadcasts = %v, want 2 personal and 1 of everyone", got)
	}
}

// ignorers is who ignores broadcasts, by person, in which channels.
type ignorers map[uuid.UUID][]uuid.UUID

func (ig ignorers) IgnoringBroadcasts(_ context.Context, channelID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	return slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { return !slices.Contains(ig[id], channelID) }), nil
}

func (ig ignorers) BroadcastsIgnoredBy(_ context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	return ig[userID], nil
}

// Who ignores mentions of everyone in a channel is mentioned by no
// <@here> there and counts no <@channel>.
func TestWhoIgnoresBroadcastsIsToldOfNone(t *testing.T) {
	h := chattest.NewStack(t)
	presences := presence.New(h.Service, h.Store, presence.WithLive(h.Presence, h.Live))
	h.Service.SetPresence(presences)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	carla, carlaID := h.Member()
	for _, id := range []uuid.UUID{bobID, carlaID} {
		if err := presences.Connected(t.Context(), presence.Connection{UserID: id, ID: id.String()}); err != nil {
			t.Fatal(err)
		}
	}
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID)   //nolint:errcheck // the counts below need it
	h.Channels.Join(carla, c.ID) //nolint:errcheck // the counts below need it
	h.Service.SetBroadcastIgnorers(ignorers{bobID: {c.ID}})
	h.Post(ada, c.ID, "<@here> standup")
	h.Post(ada, c.ID, "<@channel> lunch")
	// carla: the <@here> as her mention, the <@channel> as a broadcast.
	for who, want := range map[context.Context][2]int{bob: {0, 0}, carla: {1, 1}} {
		page, err := h.Channels.MyChannels(who, uuid.UUID{}, 0, nil)
		if err != nil || len(page.Items) != 1 {
			t.Fatalf("my channels: %v", err)
		}
		if got := [2]int{page.Items[0].Mentions, page.Items[0].Broadcasts}; got != want {
			t.Errorf("mentions, broadcasts = %v, want %v", got, want)
		}
	}
}
