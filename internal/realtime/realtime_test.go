// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package realtime

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/realtime/realtimetest"

	"github.com/bds421/rho-kit/infra/v2/outbox"
	kitcentrifuge "github.com/bds421/rho-kit/realtime/centrifuge/v2"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

func TestABadSigningKeyFailsTheStart(t *testing.T) {
	t.Parallel()
	settings := Settings{SigningKey: []byte("not a key"), PublicOrigin: "https://chat.example", Lifetime: Lifetime}
	_, err := NewServer(t.Context(), slog.New(slog.DiscardHandler), settings)
	if err == nil {
		t.Error("a key that is no PEM was accepted")
	}
}

func TestTheTokenNamesTheCallerAndIsNotCached(t *testing.T) {
	t.Parallel()
	rt := testRealtime(t)
	user := uuid.NewV7()
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{UserID: user, Role: identity.RoleMember, SessionID: uuid.NewV7()})
	res, err := Handler{rt.Tokens}.GetRealtimeToken(ctx, api.GetRealtimeTokenRequestObject{})
	if err != nil {
		t.Fatal(err)
	}
	ok := res.(api.GetRealtimeToken200JSONResponse)
	if ok.Headers.CacheControl != "no-store" {
		t.Errorf("Cache-Control %q", ok.Headers.CacheControl)
	}
	if left := time.Until(ok.Body.ExpiresAt); left <= 0 || left > Lifetime+time.Second {
		t.Errorf("token ends in %v", left)
	}
	if _, err := (Handler{rt.Tokens}).GetRealtimeToken(t.Context(), api.GetRealtimeTokenRequestObject{}); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("anonymous: %v", err)
	}
}

func TestSubscriptionsAreLimitedToWhatTheAccountMayRead(t *testing.T) {
	t.Parallel()
	me, other, readable, hidden := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	disabled := uuid.NewV7()
	rule := readers{
		active: func(_ context.Context, ids []uuid.UUID) error {
			if ids[0] == disabled {
				return identity.ErrNotFound
			}
			return nil
		},
		readable: func(_ context.Context, _, channel uuid.UUID) error {
			if channel == readable {
				return nil
			}
			return chat.ErrNotFound
		},
		guests: func(context.Context, []uuid.UUID) ([]uuid.UUID, error) { return nil, nil },
	}
	cases := []struct {
		user    uuid.UUID
		channel string
		allowed bool
	}{
		{me, chat.UserTopic(me), true},
		{me, chat.UserTopic(other), false},
		{me, chat.PublicChannels, true},
		{me, identity.DirectoryTopic, true},
		{disabled, identity.DirectoryTopic, false},
		{me, chat.ChannelTopic(readable), true},
		{me, chat.ChannelTopic(hidden), false},
		{me, "channel:not-an-id", false},
		{me, "admin:everything", false},
		{me, identity.ServerTopic, false},
		{me, identity.ServerTopic + ":" + me.String(), false},
		// What is for the admins goes to each on their own topic; nobody
		// follows the key itself.
		{me, identity.AdminsTopic, false},
		{me, identity.AdminsTopic + ":" + me.String(), false},
		{disabled, chat.UserTopic(disabled), false},
	}
	for _, c := range cases {
		err := rule.subscribeRule(t.Context(), kitcentrifuge.ChannelAuthEvent{UserID: c.user.String(), Channel: c.channel})
		if (err == nil) != c.allowed {
			t.Errorf("%s: allowed = %v, want %v", c.channel, err == nil, c.allowed)
		}
	}
	if err := rule.subscribeRule(t.Context(), kitcentrifuge.ChannelAuthEvent{UserID: "", Channel: chat.PublicChannels}); err == nil {
		t.Error("an anonymous connection subscribed")
	}
}

type recordingNode struct {
	published    []string
	unsubscribed []string
	// unreachable are the topics PublishMany fails to reach.
	unreachable []string
}

func (n *recordingNode) PublishLive(channel string, data []byte) error {
	return n.Publish(channel, data)
}

func (n *recordingNode) PublishMany(_ context.Context, channels []string, data []byte) ([]string, error) {
	var failed []string
	for _, channel := range channels {
		if slices.Contains(n.unreachable, channel) {
			failed = append(failed, channel)
			continue
		}
		n.published = append(n.published, channel+" "+string(data))
	}
	if failed != nil {
		return failed, errors.New("broker down")
	}
	return nil, nil
}

func (n *recordingNode) Publish(channel string, data []byte) error {
	n.published = append(n.published, channel+" "+string(data))
	return nil
}

func (n *recordingNode) Unsubscribe(userID, channel string) error {
	n.unsubscribed = append(n.unsubscribed, userID+" "+channel)
	return nil
}

func (n *recordingNode) Resubscribe(channel string) error {
	n.unsubscribed = append(n.unsubscribed, "* "+channel)
	return nil
}

func TestThePublisherForwardsAndUnsubscribesTheRemoved(t *testing.T) {
	t.Parallel()
	node := &recordingNode{}
	p := Publisher{Node: node}
	channel, user := uuid.NewV7(), uuid.NewV7()
	removed := chat.Event{Type: chat.MemberRemoved, Topic: chat.ChannelTopic(channel), ChannelID: channel, UserID: user}
	payload, err := removed.Payload()
	if err != nil {
		t.Fatal(err)
	}
	entry := outbox.Entry{Topic: "realtime", RoutingKey: removed.Topic, MessageType: string(removed.Type), Payload: payload}
	if err := p.Publish(t.Context(), entry); err != nil {
		t.Fatal(err)
	}
	if len(node.published) != 1 || node.published[0] != removed.Topic+" "+string(payload) {
		t.Errorf("published %v", node.published)
	}
	// The conversation's topic and its head, which says how it stands.
	if want := []string{user.String() + " " + removed.Topic, user.String() + " " + chat.HeadTopic(channel)}; !slices.Equal(node.unsubscribed, want) {
		t.Errorf("unsubscribed %v", node.unsubscribed)
	}
	if err := p.Publish(t.Context(), outbox.Entry{Topic: "elsewhere", RoutingKey: "x", Payload: payload}); err == nil {
		t.Error("an unknown topic was published")
	}
}

// A copy only modules hear reaches no browser, yet is handed to them.
func TestThePublisherHandsAServerCopyToTheModulesAlone(t *testing.T) {
	t.Parallel()
	node := &recordingNode{}
	var handed []string
	p := Publisher{Node: node, Hand: func(_ context.Context, e outbox.Entry) error {
		handed = append(handed, e.MessageType)
		return nil
	}}
	for _, key := range []string{identity.ServerTopic, identity.ServerTopic + ":" + uuid.NewV7().String()} {
		entry := outbox.Entry{Topic: "realtime", RoutingKey: key, MessageType: "connector.removed", Payload: []byte(`{}`)}
		if err := p.Publish(t.Context(), entry); err != nil {
			t.Fatal(err)
		}
	}
	if len(node.published) != 0 || len(handed) != 2 {
		t.Errorf("published %v, handed %v", node.published, handed)
	}
}

// A channel made private makes everyone follow it again, which only its
// members may.
func TestThePublisherResubscribesAChannelMadePrivate(t *testing.T) {
	t.Parallel()
	node := &recordingNode{}
	channel := uuid.NewV7()
	ev := chat.Event{Type: chat.ChannelMadePrivate, Topic: chat.ChannelTopic(channel), ChannelID: channel}
	payload, err := ev.Payload()
	if err != nil {
		t.Fatal(err)
	}
	err = (Publisher{Node: node}).Publish(t.Context(), outbox.Entry{Topic: "realtime", RoutingKey: ev.Topic, MessageType: string(ev.Type), Payload: payload})
	if err != nil {
		t.Fatal(err)
	}
	if len(node.unsubscribed) != 1 || node.unsubscribed[0] != "* "+ev.Topic {
		t.Errorf("unsubscribed %v", node.unsubscribed)
	}
}

// A new person (account.created) joins the default channels, and the
// directory hears of them.
func TestThePublisherJoinsANewPersonToTheDefaultChannels(t *testing.T) {
	t.Parallel()
	var joined uuid.UUID
	node := &recordingNode{}
	p := Publisher{Node: node, Joined: func(_ context.Context, userID uuid.UUID) error {
		joined = userID
		return nil
	}}
	person := uuid.NewV7()
	payload, err := identity.Event{Type: identity.AccountCreated, Topic: identity.DirectoryTopic, UserID: person}.Payload()
	if err != nil {
		t.Fatal(err)
	}
	entry := outbox.Entry{Topic: "realtime", RoutingKey: identity.DirectoryTopic, MessageType: string(identity.AccountCreated), Payload: payload}
	if err := p.Publish(t.Context(), entry); err != nil {
		t.Fatal(err)
	}
	if joined != person {
		t.Errorf("joined %v, want %v", joined, person)
	}
	entry.Payload = []byte(`{}`)
	if err := p.Publish(t.Context(), entry); err == nil {
		t.Error("an account.created without a person was taken")
	}
}

// A disabled account (account.disabled) ends what it observed in chat and
// one enabled again (account.enabled) tells its direct conversations.
func TestThePublisherTellsChatOfADisabledOrEnabledAccount(t *testing.T) {
	t.Parallel()
	var disabled, enabled uuid.UUID
	p := Publisher{Node: &recordingNode{},
		Disabled: func(_ context.Context, userID uuid.UUID) error { disabled = userID; return nil },
		Enabled:  func(_ context.Context, userID uuid.UUID) error { enabled = userID; return nil },
	}
	account := uuid.NewV7()
	for _, kind := range []identity.EventType{identity.AccountDisabled, identity.AccountEnabled} {
		payload, err := identity.Event{Type: kind, Topic: identity.UserTopic(account), UserID: account}.Payload()
		if err != nil {
			t.Fatal(err)
		}
		entry := outbox.Entry{Topic: "realtime", RoutingKey: identity.UserTopic(account), MessageType: string(kind), Payload: payload}
		if err := p.Publish(t.Context(), entry); err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
	}
	if disabled != account || enabled != account {
		t.Errorf("disabled %v, enabled %v, want %v", disabled, enabled, account)
	}
}

// testRealtimeSettings are serve's, with a new key and the in-memory broker.
func testRealtimeSettings(t *testing.T) Settings {
	t.Helper()
	return Settings{SigningKey: realtimetest.SigningKey(t), PublicOrigin: "https://chat.example", Lifetime: Lifetime}
}

func testRealtime(t *testing.T) *Server {
	t.Helper()
	rt, err := NewServer(t.Context(), slog.New(slog.DiscardHandler), testRealtimeSettings(t))
	if err != nil {
		t.Fatal(err)
	}
	return rt
}

// A grant's access token is only for /api/v1/mcp (docs/explanation/mcp-oauth.md, RFC 8707),
// also when the tool calls getRealtimeToken through call_api.
func TestAConnectedToolGetsNoRealtimeToken(t *testing.T) {
	t.Parallel()
	rt := testRealtime(t)
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleMember, KeyID: uuid.NewV7(), Client: "tool"})
	if _, err := (Handler{rt.Tokens}).GetRealtimeToken(ctx, api.GetRealtimeTokenRequestObject{}); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a grant's token: %v, want ErrForbidden", err)
	}
}
