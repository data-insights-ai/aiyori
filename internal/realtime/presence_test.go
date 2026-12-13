// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package realtime

import (
	"context"
	"encoding/json/v2"
	"slices"
	"testing"
	"time"
	"uuid"

	rhooutbox "github.com/bds421/rho-kit/infra/v2/outbox"
	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
	"github.com/data-insights-ai/aiyori/internal/chat/presence/presencetest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

func TestTypingIsPublishedAtOnce(t *testing.T) {
	t.Parallel()
	node := &recordingNode{}
	user, channel := uuid.NewV7(), uuid.NewV7()
	e := chat.ChannelEvent(chat.TypingStarted, channel)
	e.UserID = user
	if err := (LivePublisher{node}).Publish(t.Context(), e); err != nil {
		t.Fatal(err)
	}
	want := chat.ChannelTopic(channel) + ` {"channelId":"` + channel.String() + `","type":"typing.started","userId":"` + user.String() + `"}`
	if len(node.published) != 1 || node.published[0] != want {
		t.Errorf("published %v, want %s", node.published, want)
	}
}

func TestTheReplicaReportsItsConnectionsToChat(t *testing.T) {
	t.Parallel()
	rt := testRealtime(t)
	store := chattest.NewStore()
	rt.Chats = chat.NewService(store, chattest.Accounts{}, membackend.New())
	rt.Presence = presence.New(rt.Chats, store, presence.WithLive(presencetest.NewLive(time.Now), &presencetest.Publisher{}))
	user := uuid.NewV7()
	conn := presence.Connection{UserID: user, ID: "client-1"}
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{UserID: user, Role: identity.RoleMember})
	state := func() presence.PresenceState {
		t.Helper()
		list, err := rt.Presence.ListPresence(ctx, []uuid.UUID{user})
		if err != nil || len(list) != 1 {
			t.Fatalf("presence %v, %v", list, err)
		}
		return list[0].Presence
	}

	rt.conns.add(conn)
	rt.tellPresence(t.Context(), "connected", conn, func(ctx context.Context, p *presence.Service) error { return p.Connected(ctx, conn) })
	if got := rt.conns.all(); len(got) != 1 || got[0] != conn {
		t.Errorf("connections %v", got)
	}
	if s := state(); s != presence.Online {
		t.Errorf("connected: %s", s)
	}
	rt.conns.remove(conn.ID)
	rt.tellPresence(t.Context(), "disconnected", conn, func(ctx context.Context, p *presence.Service) error { return p.Disconnected(ctx, conn) })
	if s := state(); s != presence.Offline || len(rt.conns.all()) != 0 {
		t.Errorf("disconnected: %s", s)
	}
}

// fakeConn records what a connection is sent.
type fakeConn struct {
	id   string
	sent []statesMessage
}

func (c *fakeConn) ID() string { return c.id }

func (c *fakeConn) Send(data []byte) error {
	var m statesMessage
	if err := json.Unmarshal(data, &m); err != nil {
		return err
	}
	c.sent = append(c.sent, m)
	return nil
}

// fakeBus records what a replica sends on its channel.
type fakeBus struct{ sent [][]byte }

func (b *fakeBus) Publish(_ context.Context, _ string, payload []byte) error {
	b.sent = append(b.sent, payload)
	return nil
}

func (*fakeBus) Listen(ctx context.Context, _ func([]byte)) error {
	<-ctx.Done()
	return nil
}

func batch(t *testing.T, states ...presence.State) []byte {
	t.Helper()
	data, err := json.Marshal(busMessage{States: states})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// shown lists what a connection was told of each person, by id.
func shown(c *fakeConn) map[uuid.UUID]stateJSON {
	out := map[uuid.UUID]stateJSON{}
	for _, m := range c.sent {
		for _, s := range m.States {
			out[s.UserID] = s
		}
	}
	return out
}

func TestABatchReachesOnlyTheConnectionsThatWatchSomeoneInIt(t *testing.T) {
	t.Parallel()
	rt := testRealtime(t)
	ada, bob, carla, dan := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	adas, bobs := &fakeConn{id: "ada-1"}, &fakeConn{id: "bob-1"}
	rt.watching.connected(adas.ID())
	rt.watching.connected(bobs.ID())
	rt.watching.set(adas, ada, []presence.Grant{{UserID: bob, Presence: true, DoNotDisturb: true}, {UserID: carla, Presence: true, DoNotDisturb: true}})
	rt.watching.set(bobs, bob, []presence.Grant{{UserID: dan, Presence: true, DoNotDisturb: true}})

	rt.heard(batch(t, presence.State{UserID: bob, Presence: presence.Online}, presence.State{UserID: ada, Presence: presence.Away}))
	if len(adas.sent) != 1 || len(bobs.sent) != 0 {
		t.Fatalf("ada told %d times, bob %d: only ada watches bob, nobody ada", len(adas.sent), len(bobs.sent))
	}
	if m := adas.sent[0]; m.Type != StatesMessage || len(m.States) != 1 || m.States[0].UserID != bob || m.States[0].State != "online" {
		t.Errorf("ada heard %+v", m)
	}

	// A new list replaces the old one: ada no longer hears of bob.
	rt.watching.set(adas, ada, []presence.Grant{{UserID: carla, Presence: true}})
	rt.heard(batch(t, presence.State{UserID: bob, Presence: presence.Offline}))
	if len(adas.sent) != 1 {
		t.Errorf("ada heard of bob after she stopped showing him: %+v", adas.sent)
	}
	// A connection that ended watches nobody.
	rt.watching.forget(bobs.ID())
	rt.heard(batch(t, presence.State{UserID: dan, Presence: presence.Online}))
	if len(bobs.sent) != 0 {
		t.Errorf("an ended connection was told %+v", bobs.sent)
	}
}

func TestAWatcherSeesWhatItsGrantAllowsAndWhoAppearsOfflineAsOffline(t *testing.T) {
	t.Parallel()
	rt := testRealtime(t)
	ada, bob, carla := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	until := time.Date(2026, 12, 5, 18, 0, 0, 0, time.UTC)
	status := &presence.Status{UserID: carla, Emoji: "🌴", Text: "Away", Until: &until}
	adas, bobs := &fakeConn{id: "ada-1"}, &fakeConn{id: "bob-1"}
	rt.watching.connected(adas.ID())
	rt.watching.connected(bobs.ID())
	// Ada shares a conversation with carla; bob, a guest, too, but sees
	// nobody's do not disturb; ada watches herself as well.
	rt.watching.set(adas, ada, []presence.Grant{{UserID: carla, Presence: true, DoNotDisturb: true}, {UserID: ada, Presence: true, DoNotDisturb: true}})
	rt.watching.set(bobs, bob, []presence.Grant{{UserID: carla, Presence: true}})

	rt.heard(batch(t,
		presence.State{UserID: carla, Presence: presence.Online, Hidden: true, Status: status, DoNotDisturb: true},
		presence.State{UserID: ada, Presence: presence.Online, Hidden: true}))
	seen := shown(adas)
	if c := seen[carla]; c.State != "offline" || !c.DoNotDisturb || c.Status == nil || c.Status.Emoji != "🌴" || !c.Status.Until.Equal(until) {
		t.Errorf("ada sees carla, who appears offline, as %+v", c)
	}
	if a := seen[ada]; a.State != "online" {
		t.Errorf("ada, who appears offline, sees herself as %+v", a)
	}
	if c := shown(bobs)[carla]; c.DoNotDisturb || c.Status == nil {
		t.Errorf("the guest sees carla as %+v: her status, not her do not disturb", c)
	}

	// Without a shared conversation: the status, no presence.
	rt.watching.set(adas, ada, []presence.Grant{{UserID: carla, DoNotDisturb: true}})
	adas.sent = nil
	rt.heard(batch(t, presence.State{UserID: carla, Presence: presence.Online, Status: status}))
	if c := shown(adas)[carla]; c.State != "" || c.Status == nil {
		t.Errorf("ada, sharing nothing with carla, sees %+v", c)
	}
}

func TestAWatchListOfAConnectionHeldElsewhereGoesOnTheBus(t *testing.T) {
	t.Parallel()
	rt := testRealtime(t)
	bus := &fakeBus{}
	rt.States = bus
	w := presence.Watch{Connection: "held-elsewhere", Viewer: uuid.NewV7(), People: []presence.Grant{{UserID: uuid.NewV7(), Presence: true}}}
	if err := rt.Watch(t.Context(), w); err != nil {
		t.Fatal(err)
	}
	var m busMessage
	if len(bus.sent) != 1 || json.Unmarshal(bus.sent[0], &m) != nil ||
		m.Watch == nil || m.Watch.Connection != w.Connection || !slices.Equal(m.Watch.People, w.People) {
		t.Fatalf("bus got %q, want the watch list", bus.sent)
	}
	// No replica holds it: hearing it changes nothing here.
	rt.heard(bus.sent[0])
	if _, _, _, ok := rt.watching.listOf(w.Connection); ok {
		t.Error("a watch list was kept for a connection nobody holds")
	}

	if err := rt.Broadcast(t.Context(), []presence.State{{UserID: w.Viewer, Presence: presence.Online}}); err != nil {
		t.Fatal(err)
	}
	if len(bus.sent) != 2 || json.Unmarshal(bus.sent[1], &m) != nil || len(m.States) != 1 {
		t.Errorf("a broadcast sent %q", bus.sent[1:])
	}
}

func TestStatusAndDoNotDisturbChangesQueueThePersonsState(t *testing.T) {
	t.Parallel()
	var queued []uuid.UUID
	p := Publisher{Node: &recordingNode{}, PresenceChanged: func(ids ...uuid.UUID) { queued = append(queued, ids...) }}
	ada, bob := uuid.NewV7(), uuid.NewV7()
	for _, e := range []struct {
		t  string
		id uuid.UUID
	}{{string(chat.StatusChanged), ada}, {string(notify.AvailabilityChanged), bob}} {
		payload := []byte(`{"type":"` + e.t + `","userId":"` + e.id.String() + `"}`)
		entry := rhooutbox.Entry{Topic: outbox.Realtime, RoutingKey: identity.ServerTopic, MessageType: e.t, Payload: payload}
		if err := p.Publish(t.Context(), entry); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(queued, []uuid.UUID{ada, bob}) {
		t.Errorf("queued %v, want ada and bob", queued)
	}
	if n := p.Node.(*recordingNode); len(n.published) != 0 {
		t.Errorf("published to browsers %v: the server topic goes to modules alone", n.published)
	}
}

// A connection of a key limited to channels takes only a watch list whose
// grants were read within them: one read for the account's session, which
// shares more conversations, would tell the key's connection of people
// beyond its channels.
func TestALimitedKeysConnectionTakesOnlyGrantsReadWithinItsChannels(t *testing.T) {
	t.Parallel()
	one, two := uuid.NewV7(), uuid.NewV7()
	key := identity.Principal{UserID: uuid.NewV7(), KeyID: uuid.NewV7(), Channels: []uuid.UUID{one, two}}
	session := identity.Principal{UserID: key.UserID, SessionID: uuid.NewV7()}
	limited := func(ids ...uuid.UUID) presence.Reach { return presence.Reach{Limited: true, Channels: ids} }
	cases := map[string]struct {
		reach identity.Principal
		read  presence.Reach
		takes bool
	}{
		"the key's own list":             {key, limited(one, two), true},
		"a key limited to fewer":         {key, limited(one), true},
		"a key limited to nothing":       {key, limited(), true},
		"a session's list":               {key, presence.Reach{}, false},
		"a session's list, emptied":      {key, presence.Reach{Channels: []uuid.UUID{}}, false},
		"a key reaching another channel": {key, limited(one, uuid.NewV7()), false},
		"a session's connection":         {session, presence.Reach{}, true},
		"a session's, a key's list":      {session, limited(one), true},
	}
	for name, c := range cases {
		// As the replica holding the connection hears it: over the bus.
		data, err := json.Marshal(busMessage{Watch: &presence.Watch{Reach: c.read}})
		if err != nil {
			t.Fatal(err)
		}
		var heard busMessage
		if err := json.Unmarshal(data, &heard); err != nil || heard.Watch == nil {
			t.Fatalf("%s: %s, %v", name, data, err)
		}
		if got := withinReach(c.reach, *heard.Watch); got != c.takes {
			t.Errorf("%s: takes %t, want %t (sent %s)", name, got, c.takes, data)
		}
	}
}

// A connect the presence missed (no slot, Redis away) is told at the next
// renewal, while its connection is open, so the person shows online.
func TestAMissedConnectIsToldAtTheNextRenewal(t *testing.T) {
	t.Parallel()
	rt := testRealtime(t)
	store := chattest.NewStore()
	rt.Chats = chat.NewService(store, chattest.Accounts{}, membackend.New())
	rt.Presence = presence.New(rt.Chats, store, presence.WithLive(presencetest.NewLive(time.Now), &presencetest.Publisher{}))
	user := uuid.NewV7()
	open, closed := presence.Connection{UserID: user, ID: "open"}, presence.Connection{UserID: uuid.NewV7(), ID: "closed"}
	rt.conns.add(open)
	rt.conns.miss(open)
	rt.conns.miss(closed)
	if err := rt.connectAgain(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{UserID: user, Role: identity.RoleMember})
	list, err := rt.Presence.ListPresence(ctx, []uuid.UUID{user})
	if err != nil || len(list) != 1 || list[0].Presence != presence.Online {
		t.Errorf("presence %v, %v", list, err)
	}
	if left := rt.conns.unmissed(); len(left) != 0 {
		t.Errorf("still missed: %v", left)
	}
}
