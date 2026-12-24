// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package realtime

import (
	"context"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/outbox"
	kitcentrifuge "github.com/bds421/rho-kit/realtime/centrifuge/v2"
	gocentrifuge "github.com/centrifugal/centrifuge"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/changes"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify/waiting"
)

// What a connection that comes back is told without a query (ADR 0032):
// each topic keeps its last messages for a while in the broker, and a
// client that subscribes again within that gets what it missed. One that
// cannot be recovered refetches. Redis holds the history and may lose it
// (ADR 0007), which costs those clients the refetch.
const (
	// HistorySize is how many of a topic's last messages it keeps.
	HistorySize = 64
	historyTTL  = 5 * time.Minute
)

// MaxOwnSubscriptions is how many topics a connection may subscribe to
// itself, beside those the server subscribes it to: the workspace's, the
// conversation and thread on screen, and the conversations of the rows a
// list shows (the web app follows 40 of those). One more is refused and
// the connection stays (ADR 0032).
const MaxOwnSubscriptions = 50

// recoveryOptions keep every topic's last messages and let a subscriber
// recover them, and bound what a connection subscribes to itself.
func recoveryOptions() []kitcentrifuge.Option {
	return []kitcentrifuge.Option{
		kitcentrifuge.WithClientSubscriptionLimit(MaxOwnSubscriptions),
		kitcentrifuge.WithClientChannelLimit(maxTopics),
		kitcentrifuge.WithChannelHistory(func(string) kitcentrifuge.ChannelHistory {
			return kitcentrifuge.ChannelHistory{Size: HistorySize, TTL: historyTTL}
		}),
		kitcentrifuge.WithSubscriptionRecovery(func(string) kitcentrifuge.SubscriptionRecovery {
			return kitcentrifuge.SubscriptionRecovery{Recovery: true}
		}),
	}
}

// PublishLive implements publishing: typing and presence are worth
// nothing later, so they are kept in no history.
func (n KitNode) PublishLive(channel string, data []byte) error {
	_, err := n.Node.Publish(channel, data, gocentrifuge.WithHistory(0, 0))
	return err
}

// PublishMany implements publishing.
func (n KitNode) PublishMany(ctx context.Context, channels []string, data []byte) ([]string, error) {
	return n.Node.PublishMany(ctx, channels, data)
}

// tell sends what a change of a conversation means to those who do not
// follow the conversation's topic (ADR 0032). When what a list shows of it
// changed, its members hear how it stands now (channel.advanced, with its
// positions): on the conversation's head topic, and each on their own
// while the conversation is small. A large one (chat.LargeFrom members)
// is told on its head alone, coalesced to the latest per HeadInterval, so
// a message there costs one publish and not one per member; for one token
// lifetime after it became large it is told both ways, until every
// connection has refreshed its token and with it its head topics, so it
// is never silent. The open connections of a member added to a large
// conversation are subscribed to its head by the replicas that hold
// them (Server.FollowHead). The followers of a thread hear that it
// got news (thread.advanced), each on their own, whatever the size. What
// waits there for whoever posts is tellWaiting's.
//
// The change's outbox headers say which (changes.Headers). Members and
// followers are read now, so a person removed before this hears nothing.
// Should a publish fail, the relay sends the entry again and everyone
// hears it twice, which costs a refetch.
func (p Publisher) tell(ctx context.Context, e outbox.Entry) error {
	if e.RoutingKey == identity.AdminsTopic {
		return p.tellAdmins(ctx, e)
	}
	// Only a change on a conversation's own topic says who else is told;
	// the headers of anything else are not read.
	rest, ok := strings.CutPrefix(e.RoutingKey, "channel:")
	channelID, err := uuid.Parse(rest)
	if !ok || err != nil {
		return nil
	}
	if e.MessageType == waiting.EventChanged {
		return p.tellWaiting(ctx, e, channelID)
	}
	if len(e.Headers) == 0 {
		return nil
	}
	headers, err := e.HeadersMap()
	if err != nil {
		return err
	}
	told, err := changes.ParseHeaders(headers)
	if err != nil {
		return err
	}
	if told.Members {
		if err := p.tellMembers(ctx, e, channelID, told.Advance); err != nil {
			return err
		}
	}
	if told.Thread != (uuid.UUID{}) && p.Followers != nil {
		ids, err := p.Followers(ctx, channelID, told.Thread)
		if err != nil {
			return fmt.Errorf("realtime: who to tell: %w", err)
		}
		return p.publishTo(ctx, ids, changes.ThreadAdvancedPayload(channelID, told.Thread))
	}
	return nil
}

// tellAdmins tells each admin, listed now, an event on
// identity.AdminsTopic on their own topic.
func (p Publisher) tellAdmins(ctx context.Context, e outbox.Entry) error {
	if p.Admins == nil {
		return nil
	}
	ids, err := p.Admins(ctx)
	if err != nil {
		return fmt.Errorf("realtime: who to tell of the statistics: %w", err)
	}
	return p.publishTo(ctx, ids, e.Payload)
}

// tellWaiting tells the members of a small conversation, each on their own
// topic, that a proposal whoever posts there decides came or went (a
// suggested edit, a workflow's first write, an entry of the record):
// "Waiting for you" shows it on another page.
func (p Publisher) tellWaiting(ctx context.Context, e outbox.Entry, channelID uuid.UUID) error {
	if p.MembersIfSmall == nil {
		return nil
	}
	ids, err := p.MembersIfSmall(ctx, channelID)
	if err != nil {
		return fmt.Errorf("realtime: who to tell what waits: %w", err)
	}
	return p.publishTo(ctx, ids, e.Payload)
}

// HeadInterval is how often at most a large conversation's head topic
// carries how it stands; what changes in between is in the next one.
const HeadInterval = 2 * time.Second

// tellMembers tells a conversation's members how it stands after a change.
func (p Publisher) tellMembers(ctx context.Context, e outbox.Entry, channelID uuid.UUID, head chat.Advance) error {
	payload := changes.AdvancedPayload(channelID, head)
	publish := p.Node.Publish
	if head.Large && p.Coalesced != nil {
		publish = p.Coalesced
	}
	if err := publish(chat.HeadTopic(channelID), payload); err != nil {
		return err
	}
	added := e.MessageType == string(chat.MemberAdded)
	if id, err := userOf(e); err == nil && head.Large && added && p.FollowHead != nil {
		if err := p.FollowHead(id, channelID); err != nil {
			return err
		}
	}
	// A member added while it is told both ways is told on the head alone:
	// the newcomer's connections were just subscribed to it, and telling
	// every member of every one added would cost the square of a bulk add.
	if (head.Large && (added || !p.bothWays(head))) || p.Members == nil {
		return nil
	}
	ids, err := p.Members(ctx, channelID)
	if err != nil {
		return fmt.Errorf("realtime: who to tell: %w", err)
	}
	return p.publishTo(ctx, ids, payload)
}

// bothWays reports a conversation that became large less than a token
// lifetime ago: some connection may not have its head topic yet.
func (p Publisher) bothWays(head chat.Advance) bool {
	now := time.Now
	if p.Now != nil {
		now = p.Now
	}
	return !head.LargeSince.IsZero() && now().Sub(head.LargeSince) < max(p.Lifetime, Lifetime)+time.Minute
}

// publishTo publishes payload on the own topic of each of the people.
func (p Publisher) publishTo(ctx context.Context, ids []uuid.UUID, payload []byte) error {
	topics := make([]string, len(ids))
	for i, userID := range ids {
		topics[i] = chat.UserTopic(userID)
	}
	if failed, err := p.Node.PublishMany(ctx, topics, payload); err != nil {
		return fmt.Errorf("realtime: %d of %d people not told: %w", len(failed), len(topics), err)
	}
	return nil
}
