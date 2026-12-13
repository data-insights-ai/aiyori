// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package app

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"os"
	"testing"
	"time"
	"uuid"

	kitcentrifuge "github.com/bds421/rho-kit/realtime/centrifuge/v2"
	gocentrifuge "github.com/centrifugal/centrifuge"
	"github.com/coder/websocket"
	goredis "github.com/redis/go-redis/v9"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
	chatredis "github.com/data-insights-ai/aiyori/internal/chat/redis"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/realtime"
)

// replicas are two realtime servers of one world on one Redis, as serve
// runs them behind a load balancer: Centrifuge's broker for the topics,
// and the replicas' state channels and presence under a prefix of the
// test's own.
func replicas(t *testing.T, s *chatWorld) (a, b *realtime.Server, addrA, addrB string) {
	t.Helper()
	addr := cmp.Or(os.Getenv("TEST_REDIS"), "127.0.0.1:56470")
	client := goredis.NewClient(&goredis.Options{Addr: addr})
	t.Cleanup(func() { _ = client.Close() })
	prefix := "test:" + uuid.NewV7().String() + ":"
	replica := func() (*realtime.Server, string) {
		settings := testRealtimeSettings(t)
		settings.Lifetime = shortLifetime
		settings.Backend = kitcentrifuge.RedisBackend(kitcentrifuge.RedisBackendConfig{
			Shards: []gocentrifuge.RedisShardConfig{{Address: addr}}, Prefix: prefix + "centrifuge",
		})
		return liveRealtimeWith(t, s, settings, func(rt *realtime.Server) {
			rt.States = chatredis.NewStates(client, prefix)
			rt.Presence = presence.New(s.chats, s.store,
				presence.WithLive(chatredis.NewPresence(client, prefix), realtime.LivePublisher{Node: realtime.KitNode{Node: rt.Node}}),
				presence.WithStates(rt, rt))
			ctx, stop := context.WithCancel(context.Background())
			done := make(chan error)
			go func() { done <- rt.ListenStates(ctx) }()
			t.Cleanup(func() {
				stop()
				if err := <-done; err != nil {
					t.Errorf("listen: %v", err)
				}
			})
		})
	}
	a, addrA = replica()
	b, addrB = replica()
	return a, b, addrA, addrB
}

// connectAs opens a connection of p's on addr and returns it with its
// client id.
func connectAs(t *testing.T, rt *realtime.Server, addr string, p identity.Principal) (*rtClient, string) {
	t.Helper()
	c := dialRealtime(t, addr)
	tok, _ := token(t, rt.Tokens, p)
	f := c.call("connect", map[string]any{"token": tok})
	if f.Error != nil || f.Connect == nil || f.Connect.Client == "" {
		t.Fatalf("connect: %+v", f)
	}
	return c, f.Connect.Client
}

// presenceStates waits for a presence.states message and returns what it
// says of each person.
func (c *rtClient) presenceStates() map[uuid.UUID]map[string]any {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(c.t.Context(), time.Minute)
	defer cancel()
	for {
		for i, p := range c.pushes {
			if p.Message == nil {
				continue
			}
			c.pushes = append(c.pushes[:i], c.pushes[i+1:]...)
			var m struct {
				Type   string           `json:"type"`
				States []map[string]any `json:"states"`
			}
			if err := json.Unmarshal(p.Message.Data, &m); err != nil || m.Type != realtime.StatesMessage {
				c.t.Fatalf("message %s: %v", p.Message.Data, err)
			}
			out := map[uuid.UUID]map[string]any{}
			for _, st := range m.States {
				id, _ := uuid.Parse(st["userId"].(string))
				out[id] = st
			}
			return out
		}
		c.read(ctx)
	}
}

// Ada's browser is held by one replica, bob's by the other, and ada's
// request to watch bob is answered by bob's: the watch list goes to the
// replica that holds ada's connection, which then tells her of bob's
// presence and status as bob's replica notices it, and bob's typing
// reaches her on the conversation's topic. A replica that stops ends
// its connections with a reconnect and admits no new one.
func TestPresenceAndTypingCrossReplicasToTheConnectionsThatWatch(t *testing.T) {
	s := newChatWorld(t)
	a, b, addrA, addrB := replicas(t, s)
	ada, _ := identity.PrincipalFrom(s.ada)
	bob, _ := identity.PrincipalFrom(s.bob)
	direct, err := s.rooms.OpenDirect(s.ada, []uuid.UUID{bob.UserID})
	if err != nil {
		t.Fatal(err)
	}

	adas, adaConn := connectAs(t, a, addrA, ada)
	if f := adas.call("subscribe", map[string]any{"channel": chat.ChannelTopic(direct.ID)}); f.Error != nil {
		t.Fatalf("subscribe: %+v", f.Error)
	}
	// The request lands on bob's replica, which does not hold ada's connection.
	views, err := b.Presence.Watch(s.ada, adaConn, []uuid.UUID{bob.UserID})
	if err != nil || len(views) != 1 || views[0].Presence != presence.Offline {
		t.Fatalf("watch: %+v, %v; want bob offline", views, err)
	}

	connectAs(t, b, addrB, bob)
	online(t, b.Presence, s.ada, bob.UserID)
	if err := b.Presence.FlushStates(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := adas.presenceStates()[bob.UserID]; got["state"] != "online" || got["doNotDisturb"] != false {
		t.Errorf("ada heard bob as %v", got)
	}

	// A status bob sets is queued by the relay (Changed), on whichever replica.
	if _, err := b.Presence.SetStatus(s.bob, presence.NewStatus{Emoji: "🎧", Text: "Focus"}); err != nil {
		t.Fatal(err)
	}
	a.Presence.Changed(bob.UserID)
	if err := a.Presence.FlushStates(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := adas.presenceStates()[bob.UserID]; got["status"] == nil || got["status"].(map[string]any)["text"] != "Focus" {
		t.Errorf("ada heard bob's status as %v", got)
	}

	if err := b.Presence.Typing(s.bob, direct.ID, uuid.UUID{}); err != nil {
		t.Fatal(err)
	}
	heardTyping(t, adas, direct.ID, bob.UserID)

	// Ada's replica stops: her connection ends with a reconnect, and a new
	// one to it is refused to its backoff.
	if err := a.Node.Drain(t.Context(), 10*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	endedWith(t, adas, gocentrifuge.DisconnectShutdown.Code)
	again := dialRealtime(t, addrA)
	tok, _ := token(t, a.Tokens, ada)
	f := again.call("connect", map[string]any{"token": tok})
	if f.Error == nil || f.Error.Code != int(gocentrifuge.ErrorTooManyRequests.Code) || !f.Error.Temporary {
		t.Errorf("a connection to a draining replica: %+v, want temporary %d", f.Error, gocentrifuge.ErrorTooManyRequests.Code)
	}
}

// online waits until the replica of p has recorded person's connection,
// which it does beside the node; its deadline only catches a hang.
func online(t *testing.T, p *presence.Service, as context.Context, person uuid.UUID) {
	t.Helper()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	deadline := time.After(time.Minute)
	for {
		if v, err := p.ListPresence(as, []uuid.UUID{person}); err == nil && v[0].Presence == presence.Online {
			return
		}
		select {
		case <-deadline:
			t.Fatal("the connection was never recorded")
		case <-tick.C:
		}
	}
}

// heardTyping waits for person's typing on the conversation's topic.
func heardTyping(t *testing.T, c *rtClient, channel, person uuid.UUID) {
	t.Helper()
	var typing struct {
		Type   string    `json:"type"`
		UserID uuid.UUID `json:"userId"`
	}
	err := json.Unmarshal(c.push(chat.ChannelTopic(channel)).Pub.Data, &typing)
	if err != nil || typing.Type != string(chat.TypingStarted) || typing.UserID != person {
		t.Errorf("heard %+v, %v; want typing", typing, err)
	}
}

// endedWith waits until the server closed c and checks the close code.
func endedWith(t *testing.T, c *rtClient, code uint32) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	select {
	case <-c.conn.Done():
		if got := websocket.CloseStatus(c.conn.Err()); got != websocket.StatusCode(code) {
			t.Fatalf("the connection ended with %d, want %d", got, code)
		}
	case <-ctx.Done():
		t.Fatal("the connection did not end")
	}
}
