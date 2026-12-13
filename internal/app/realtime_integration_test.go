// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package app

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	gocentrifuge "github.com/centrifugal/centrifuge"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/realtime"
	"github.com/data-insights-ai/aiyori/internal/realtimeclient"
)

// shortLifetime stands in for realtimeLifetime: the shortest token that
// issue still makes last its lifetime.
const shortLifetime = time.Second

// liveRealtime is the realtime server of serve on the world's database,
// With tokens of shortLifetime, and the address of its WebSocket.
func liveRealtime(t *testing.T, s *chatWorld, with ...func(*realtime.Server)) (*realtime.Server, string) {
	t.Helper()
	rtSettings := testRealtimeSettings(t)
	rtSettings.Lifetime = shortLifetime
	return liveRealtimeWith(t, s, rtSettings, with...)
}

// liveRealtimeWith is liveRealtime with settings of its own; with set up
// the server before its node starts.
func liveRealtimeWith(t *testing.T, s *chatWorld, rtSettings realtime.Settings, with ...func(*realtime.Server)) (*realtime.Server, string) {
	t.Helper()
	rt, err := realtime.NewServer(t.Context(), slog.New(slog.DiscardHandler), rtSettings)
	if err != nil {
		t.Fatal(err)
	}
	rt.Identities, rt.Chats = s.ids, s.chats
	for _, w := range with {
		w(rt)
	}
	run, stop := context.WithCancel(context.Background())
	stopped := make(chan error)
	go func() { stopped <- rt.Node.Start(run) }()
	t.Cleanup(func() {
		stop()
		if err := <-stopped; err != nil {
			t.Errorf("node: %v", err)
		}
		if err := rt.Node.Stop(context.Background()); err != nil {
			t.Errorf("node stop: %v", err)
		}
	})
	ready := time.NewTicker(time.Millisecond)
	defer ready.Stop()
	for !rt.Node.Ready() {
		select {
		case err := <-stopped:
			t.Fatalf("node ended: %v", err)
		case <-ready.C:
		}
	}
	server := httptest.NewServer(rt.Routes().Websocket)
	t.Cleanup(server.Close)
	return rt, "ws" + strings.TrimPrefix(server.URL, "http")
}

// rtClient is a test's realtime connection (internal/realtimeclient): its
// calls fail the test unless the server answered, and its pushes queue up
// in arrival order for the test to wait for or look through. Its waits
// give up after a minute, which only a hang reaches.
type rtClient struct {
	t    *testing.T
	conn *realtimeclient.Conn
	// arrived are the pushes not yet read; pushes those read while waiting.
	arrived chan rtPush
	pushes  []rtPush
}

type (
	rtPush  = realtimeclient.Push
	rtError = realtimeclient.ReplyError
	rtFrame = realtimeclient.Frame
)

// arrivals is how many pushes a test's connection holds unread.
const arrivals = 1024

func dialRealtime(t *testing.T, address string) *rtClient {
	t.Helper()
	return dialRealtimeAt(t, address, nil)
}

// dialRealtimeAt is dialRealtime that recovers from the positions at
// (realtimeclient.Positions), as the page does after a reconnect.
func dialRealtimeAt(t *testing.T, address string, at *realtimeclient.Positions) *rtClient {
	t.Helper()
	c := &rtClient{t: t, arrived: make(chan rtPush, arrivals)}
	conn, err := realtimeclient.Dial(t.Context(), address, realtimeclient.Options{
		Header:    http.Header{"Origin": {"https://chat.example"}},
		Hear:      func(p rtPush) { c.arrived <- p },
		Positions: at,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(conn.Close)
	c.conn = conn
	return c
}

// call sends one command and returns its reply, a refusal included.
func (c *rtClient) call(command string, body any) rtFrame {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(c.t.Context(), time.Minute)
	defer cancel()
	f, err := c.conn.Call(ctx, command, body)
	if _, refused := realtimeclient.Refused(err); err != nil && !refused {
		c.t.Fatalf("%s: %v", command, err)
	}
	return f
}

// push waits for a publication on channel.
func (c *rtClient) push(channel string) rtPush {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(c.t.Context(), time.Minute)
	defer cancel()
	for {
		for i, p := range c.pushes {
			if p.Channel == channel && p.Pub != nil {
				c.pushes = append(c.pushes[:i], c.pushes[i+1:]...)
				return p
			}
		}
		c.read(ctx)
	}
}

// unsubscribed waits for the server to end the subscription to channel,
// returns its code and forgets the pushes before it.
func (c *rtClient) unsubscribed(channel string) int {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(c.t.Context(), time.Minute)
	defer cancel()
	for {
		for i, p := range c.pushes {
			if p.Channel == channel && p.Unsubscribe != nil {
				c.pushes = c.pushes[i+1:]
				return p.Unsubscribe.Code
			}
		}
		c.read(ctx)
	}
}

// read waits for the next push and keeps it. A push the server sent
// before it closed the connection is read before the close is: the
// reading goroutine hands every push over before it ends the connection.
func (c *rtClient) read(ctx context.Context) {
	c.t.Helper()
	select {
	case p := <-c.arrived:
		c.pushes = append(c.pushes, p)
	case <-c.conn.Done():
		select {
		case p := <-c.arrived:
			c.pushes = append(c.pushes, p)
			return
		default:
		}
		c.t.Fatalf("read: %v", c.conn.Err())
	case <-ctx.Done():
		c.t.Fatalf("read: %v", ctx.Err())
	}
}

// token is what getRealtimeToken gives p, and when it expires.
func token(t *testing.T, tokens realtime.Tokens, p identity.Principal) (string, time.Time) {
	t.Helper()
	token, expires, err := tokens.Issue(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	return token, expires
}

// published publishes an event on channel and checks that c hears it.
func published(t *testing.T, rt *realtime.Server, c *rtClient, channel string) {
	t.Helper()
	if _, err := rt.Node.Publish(channel, []byte(`{"type":"resync"}`)); err != nil {
		t.Fatal(err)
	}
	c.push(channel)
}

// The browser refreshes its token on the open connection: the connection
// and its subscription outlive the token they started with. Without a
// refresh policy the node closed it when that token expired.
func TestARealtimeConnectionOutlivesItsTokens(t *testing.T) {
	s := newChatWorld(t)
	rt, address := liveRealtime(t, s)
	ada, _ := identity.PrincipalFrom(s.ada)
	c := dialRealtime(t, address)
	current, expires := token(t, rt.Tokens, ada)
	f := c.call("connect", map[string]any{"token": current})
	if f.Error != nil || f.Connect == nil || !f.Connect.Expires || f.Connect.TTL <= 0 || !f.Connect.Subs[chat.UserTopic(ada.UserID)].Recoverable {
		t.Fatalf("connect: %+v %+v, want the own topic subscribed and recoverable", f.Error, f.Connect)
	}
	// The account's own topic, which the server subscribed as it connected.
	topic := chat.UserTopic(ada.UserID)
	// Wait out the token the connection holds, as the SDK does before it asks
	// for the next one.
	select {
	case <-time.After(time.Until(expires)):
	case <-t.Context().Done():
		t.Fatal(t.Context().Err())
	}
	current, _ = token(t, rt.Tokens, ada)
	if f := c.call("refresh", map[string]any{"token": current}); f.Error != nil || f.Refresh == nil || f.Refresh.TTL <= 0 {
		t.Fatalf("refresh: %+v %+v", f.Error, f.Refresh)
	}
	published(t, rt, c, topic)
}

// A browser that reconnects with the token it kept (after sleep, a network
// break or an api restart) is told it expired, fetches a new one and
// subscribes again, instead of being refused for good.
func TestAReconnectWithAnExpiredTokenGetsANewOne(t *testing.T) {
	s := newChatWorld(t)
	rt, address := liveRealtime(t, s)
	ada, _ := identity.PrincipalFrom(s.ada)
	general := s.channel(chat.KindPublic, "general")

	stale := rt.Tokens
	stale.Now = func() time.Time { return time.Now().Add(-time.Hour) }
	kept, _ := token(t, stale, ada)
	first := dialRealtime(t, address)
	if f := first.call("connect", map[string]any{"token": kept}); f.Error == nil || f.Error.Code != int(gocentrifuge.ErrorTokenExpired.Code) {
		t.Fatalf("connect with an expired token: %+v, want token expired", f.Error)
	}

	fresh, _ := token(t, rt.Tokens, ada)
	again := dialRealtime(t, address)
	if f := again.call("connect", map[string]any{"token": fresh}); f.Error != nil {
		t.Fatalf("connect with a new token: %+v", f.Error)
	}
	topic := chat.ChannelTopic(general)
	if f := again.call("subscribe", map[string]any{"channel": topic}); f.Error != nil {
		t.Fatalf("subscribe: %+v", f.Error)
	}
	published(t, rt, again, topic)
}
