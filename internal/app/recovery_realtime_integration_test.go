// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package app

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"testing"
	"time"
	"uuid"

	kitcentrifuge "github.com/bds421/rho-kit/realtime/centrifuge/v2"
	gocentrifuge "github.com/centrifugal/centrifuge"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/realtime"
	"github.com/data-insights-ai/aiyori/internal/realtimeclient"
)

// recoveringRealtime is the realtime server of serve on Redis, Centrifuge's
// broker that keeps each topic's history, under a prefix of the test's own.
func recoveringRealtime(t *testing.T, s *chatWorld) (*realtime.Server, string) {
	t.Helper()
	settings := testRealtimeSettings(t)
	settings.Backend = kitcentrifuge.RedisBackend(kitcentrifuge.RedisBackendConfig{
		Shards: []gocentrifuge.RedisShardConfig{{Address: cmp.Or(os.Getenv("TEST_REDIS"), "127.0.0.1:56470")}},
		Prefix: "test:" + uuid.NewV7().String() + ":centrifuge",
	})
	return liveRealtimeWith(t, s, settings)
}

// recovery is a person's connection to the own topic and a conversation's
// that hears one publication on each, drops, and misses more on each; then a second connection recovers from where the first stood.
type recovery struct {
	rt            *realtime.Server
	address       string
	who           identity.Principal
	user, channel string
	at            *realtimeclient.Positions
}

func newRecovery(t *testing.T) recovery {
	t.Helper()
	s := newChatWorld(t)
	rt, address := recoveringRealtime(t, s)
	ada, _ := identity.PrincipalFrom(s.ada)
	return recovery{rt: rt, address: address, who: ada, user: chat.UserTopic(ada.UserID),
		channel: chat.ChannelTopic(s.channel(chat.KindPublic, "general")), at: realtimeclient.NewPositions()}
}

// connect opens a connection that recovers from r.at and subscribes to
// the conversation; it returns the connect's and the subscribe's results.
func (r recovery) connect(t *testing.T) (*rtClient, realtimeclient.Sub, realtimeclient.Sub) {
	t.Helper()
	c := dialRealtimeAt(t, r.address, r.at)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	tok, _ := token(t, r.rt.Tokens, r.who)
	res, err := c.conn.Connect(ctx, tok, "test")
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	sub, err := c.conn.Subscribe(ctx, r.channel)
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	return c, res.Subs[r.user], sub
}

func (r recovery) publish(t *testing.T, topic string, n int) {
	t.Helper()
	if _, err := r.rt.Node.Publish(topic, fmt.Appendf(nil, `{"type":"resync","n":%d}`, n)); err != nil {
		t.Fatal(err)
	}
}

// dropAfterOne hears one publication on each topic, then drops, and
// missed more are published on each while it is away.
func (r recovery) dropAfterOne(t *testing.T, missed int) {
	t.Helper()
	first, _, _ := r.connect(t)
	for _, topic := range []string{r.user, r.channel} {
		r.publish(t, topic, 0)
		first.push(topic)
	}
	first.conn.Close()
	<-first.conn.Done()
	for _, topic := range []string{r.user, r.channel} {
		for n := 1; n <= missed; n++ {
			r.publish(t, topic, n)
		}
	}
}

// A connection that comes back within the history is sent what it
// missed, in order, on the own topic (connect) and the conversation's
// (subscribe): the page refetches nothing.
func TestAReconnectRecoversWhatItMissed(t *testing.T) {
	r := newRecovery(t)
	r.dropAfterOne(t, 3)
	again, user, channel := r.connect(t)
	if !user.WasRecovering || !user.Recovered || !channel.WasRecovering || !channel.Recovered {
		t.Fatalf("recovered: own topic %+v, conversation %+v", user, channel)
	}
	for _, topic := range []string{r.user, r.channel} {
		for n := 1; n <= 3; n++ {
			if got, want := string(again.push(topic).Pub.Data), fmt.Sprintf(`{"type":"resync","n":%d}`, n); got != want {
				t.Errorf("%s: heard %s, want %s", topic, got, want)
			}
		}
	}
}

// A connection away longer than the history keeps (realtime.HistorySize) is told
// it could not be recovered: the page refetches instead.
func TestAReconnectBeyondTheHistoryIsNotRecovered(t *testing.T) {
	r := newRecovery(t)
	r.dropAfterOne(t, realtime.HistorySize+1)
	_, user, channel := r.connect(t)
	if !user.WasRecovering || user.Recovered || !channel.WasRecovering || channel.Recovered {
		t.Fatalf("recovered: own topic %+v, conversation %+v, want neither", user, channel)
	}
}
