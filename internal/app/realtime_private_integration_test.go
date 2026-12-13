// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package app

import (
	"context"
	"slices"
	"strings"
	"testing"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	rhooutbox "github.com/bds421/rho-kit/infra/v2/outbox"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/outbox"
	"github.com/data-insights-ai/aiyori/internal/realtime"
)

// A public channel made private: whoever followed it without being a
// member hears nothing of it afterwards and may not follow it again;
// members follow it again and hear of it.
func TestAChannelMadePrivateIsHeardOnlyByItsMembers(t *testing.T) {
	s := newChatWorld(t)
	rt, address := liveRealtime(t, s)
	eve := s.person("Eve")
	general := must(s.rooms.CreateChannel(s.ada, channels.NewChannel{Name: "general", Kind: chat.KindPublic}))(t)
	must(s.rooms.Join(s.bob, general.ID))(t)
	topic := chat.ChannelTopic(general.ID)
	connect := func(as context.Context) *rtClient {
		p, err := identity.PrincipalFrom(as)
		if err != nil {
			t.Fatal(err)
		}
		c := dialRealtime(t, address)
		current, _ := token(t, rt.Tokens, p)
		if f := c.call("connect", map[string]any{"token": current}); f.Error != nil {
			t.Fatalf("connect: %+v", f.Error)
		}
		return c
	}
	follow := func(c *rtClient, channel string) *rtError {
		return c.call("subscribe", map[string]any{"channel": channel}).Error
	}
	bob, outsider := connect(s.bob), connect(eve)
	for _, c := range []*rtClient{bob, outsider} {
		if err := follow(c, topic); err != nil {
			t.Fatalf("following the public channel: %+v", err)
		}
	}
	if err := follow(outsider, identity.DirectoryTopic); err != nil {
		t.Fatal(err)
	}

	private := chat.KindPrivate
	must(s.rooms.UpdateChannel(s.ada, general.ID, channels.ChannelChange{Kind: &private}))(t)
	// Everyone who followed it hears of the change itself (ids only, of a
	// channel they knew), then loses the subscription.
	relayRealtime(t, s.pool, realtime.Publisher{Node: realtime.KitNode{Node: rt.Node}})
	for _, c := range []*rtClient{bob, outsider} {
		if code := c.unsubscribed(topic); code != 2500 {
			t.Errorf("unsubscribed with %d, want 2500 (subscribe again)", code)
		}
	}
	if err := follow(outsider, topic); err == nil {
		t.Error("a non-member follows the private channel again")
	}
	if err := follow(bob, topic); err != nil {
		t.Errorf("a member follows it again: %+v", err)
	}

	must(s.posts.Post(s.ada, general.ID, chat.NewMessage{Markdown: "only for members"}))(t)
	relayRealtime(t, s.pool, realtime.Publisher{Node: realtime.KitNode{Node: rt.Node}})
	bob.push(topic)
	// The outsider's next publication is the directory's: nothing of the
	// channel came before it.
	published(t, rt, outsider, identity.DirectoryTopic)
	if slices.ContainsFunc(outsider.pushes, func(p rtPush) bool { return p.Channel == topic }) {
		t.Error("the outsider heard of the private channel")
	}
}

// relayRealtime hands the pending realtime entries of the outbox to p, in
// the order they were written, as the relay does.
func relayRealtime(t *testing.T, pool *pgxbackend.Pool, p realtime.Publisher) {
	t.Helper()
	rows, err := pool.Pool().Query(t.Context(), `UPDATE outbox.outbox_entries SET status = 'published', published_at = now()
		WHERE status = 'pending' AND topic = $1 RETURNING id, topic, routing_key, message_type, payload, coalesce(headers, 'null')`, outbox.Realtime)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (rhooutbox.Entry, error) {
		var e rhooutbox.Entry
		err := r.Scan(&e.ID, &e.Topic, &e.RoutingKey, &e.MessageType, &e.Payload, &e.Headers)
		if string(e.Headers) == "null" {
			e.Headers = nil
		}
		return e, err
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(entries, func(a, b rhooutbox.Entry) int { return strings.Compare(a.ID.String(), b.ID.String()) })
	for _, e := range entries {
		if err := p.Publish(t.Context(), e); err != nil {
			t.Fatal(err)
		}
	}
}
