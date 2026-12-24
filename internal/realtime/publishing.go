// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package realtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"uuid"

	rhooutbox "github.com/bds421/rho-kit/infra/v2/outbox"
	kitcentrifuge "github.com/bds421/rho-kit/realtime/centrifuge/v2"
	gocentrifuge "github.com/centrifugal/centrifuge"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// publishing is the part of the node the publisher uses.
type publishing interface {
	Publish(channel string, data []byte) error
	// PublishLive publishes what is worth nothing later: no connection
	// that comes back recovers it.
	PublishLive(channel string, data []byte) error
	// PublishMany publishes data on every channel and returns those it
	// did not reach.
	PublishMany(ctx context.Context, channels []string, data []byte) ([]string, error)
	Unsubscribe(userID, channel string) error
	// Resubscribe drops every subscription to channel, on every node; the
	// clients subscribe again, through subscribeRule.
	Resubscribe(channel string) error
}

// Publisher is the outbox relay's publisher.
type Publisher struct {
	Node publishing
	// Joined runs for a new person (account.created): chat joins them to
	// the default channels.
	Joined func(ctx context.Context, userID uuid.UUID) error
	// Disabled runs for a disabled or erased account (account.disabled):
	// chat ends observe mode where it was the observer and tells the
	// partners of its direct conversations.
	Disabled func(ctx context.Context, userID uuid.UUID) error
	// Enabled runs for an account enabled again (account.enabled): chat
	// tells the partners of its direct conversations.
	Enabled func(ctx context.Context, userID uuid.UUID) error
	// Admitted runs for a guest who accepted its invitation
	// (guest.admitted): chat adds it to the invitation's channels.
	Admitted func(ctx context.Context, userID uuid.UUID) error
	// Reconnect lets an account's connections subscribe anew, after its
	// role changed or a guest was added to a channel (docs/explanation/guests.md).
	Reconnect func(ctx context.Context, userID uuid.UUID)
	// Guests returns those of ids that are guests.
	Guests func(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
	// Hand inserts the modules' jobs of an entry the core reacted to
	// (hearings).
	Hand func(ctx context.Context, e rhooutbox.Entry) error
	// Members lists a conversation's members and Followers a thread's
	// followers, at the time of telling: who is told on their own topic
	// what they do not follow on the conversation's (tell).
	Members   func(ctx context.Context, channelID uuid.UUID) ([]uuid.UUID, error)
	Followers func(ctx context.Context, channelID, rootID uuid.UUID) ([]uuid.UUID, error)
	// MembersIfSmall lists the members of a conversation that is not
	// large, told what waits there for whoever posts (tellWaiting).
	MembersIfSmall func(ctx context.Context, channelID uuid.UUID) ([]uuid.UUID, error)
	// Admins lists the enabled admins, told what is on AdminsTopic.
	Admins func(ctx context.Context) ([]uuid.UUID, error)
	// Coalesced publishes on a large conversation's head topic, the latest
	// per HeadInterval (Server.PublishHead); nil publishes each at once.
	Coalesced func(channel string, data []byte) error
	// FollowHead has every replica subscribe the connections it holds of
	// a person who joined a large conversation to its head topic
	// (Server.FollowHead).
	FollowHead func(userID, channelID uuid.UUID) error
	// PrivateHead has every replica end the head topic of a conversation
	// made private for the connections of non-members (Server.PrivateHead).
	PrivateHead func(channelID uuid.UUID) error
	// PresenceChanged queues a person's state for the replicas' next batch
	// (presence.Service.Changed): their status or do not disturb changed.
	PresenceChanged func(ids ...uuid.UUID)
	// Lifetime is how long a connection token lasts (Settings.Lifetime) and
	// Now the clock, time.Now when nil: a conversation that became large
	// is told both ways for that long (bothWays).
	Lifetime time.Duration
	Now      func() time.Time
}

// Publish implements rhooutbox.Publisher. A member.removed event also ends
// the removed person's subscription, so they stop hearing of the channel;
// channel.private makes every subscriber subscribe again, which only
// members may then, and ends the head topic of non-members; account.created joins the person to the default
// channels; guest.admitted joins a guest to its invitation's
// channels; role.changed, and member.added of a guest, reconnect the
// account so it subscribes under its new rights; account.disabled ends what the account observed and, with
// account.enabled, tells its direct conversations; status.changed and
// availability.changed queue the person's presence state. Should any
// of these fail, the relay sends the entry again, and browsers get the
// event twice, which costs them a refetch. Once they succeed it inserts a
// job for each module that hears the entry (hearings) while it tells
// those who do not follow the conversation's topic (tell); should either
// fail the relay sends the entry again, and the jobs, unique by entry and
// module, are not doubled.
func (p Publisher) Publish(ctx context.Context, e rhooutbox.Entry) error {
	if e.Topic != outbox.Realtime {
		return fmt.Errorf("realtime: unknown outbox topic %q", e.Topic)
	}
	// A copy for the modules alone (the kind identity.ServerTopic, with or
	// without a name after its colon) goes to no browser, and one for the
	// admins to each of them (tell).
	if kind := ClassifyChannel(e.RoutingKey); kind != identity.ServerTopic && kind != identity.AdminsTopic {
		if err := p.Node.Publish(e.RoutingKey, e.Payload); err != nil {
			return err
		}
	}
	if err := p.react(ctx, e); err != nil {
		return err
	}
	if err := p.presenceNews(e); err != nil {
		return err
	}
	// Last: telling many people is what fails most easily, and neither a
	// removed member's subscription nor a module's job waits for it. The
	// modules' jobs (a transaction) and the telling (lookups and
	// publishes) do not depend on each other, so they run at once: the
	// conversation's next entry waits for this one, and a message.posted
	// spent 4 of its 7 ms on the jobs and most of the rest on the telling.
	handed := make(chan error, 1)
	go func() {
		if p.Hand == nil {
			handed <- nil
			return
		}
		handed <- p.Hand(ctx, e)
	}()
	told := p.tell(ctx, e)
	return errors.Join(<-handed, told)
}

// react is the core's own reaction to an entry.
func (p Publisher) react(ctx context.Context, e rhooutbox.Entry) error {
	switch {
	case e.MessageType == string(identity.AccountCreated) || e.MessageType == string(identity.AccountDisabled) ||
		e.MessageType == string(identity.AccountEnabled):
		return p.account(ctx, e)
	case e.MessageType == string(identity.GuestAdmitted) && p.Admitted != nil:
		id, err := userOf(e)
		if err != nil {
			return err
		}
		return p.Admitted(ctx, id)
	case e.MessageType == string(identity.RoleChanged), e.MessageType == string(chat.MemberAdded):
		return p.reconnect(ctx, e)
	case e.MessageType == string(chat.MemberRemoved):
		id, err := userOf(e)
		if err != nil {
			return err
		}
		// The conversation's own topic and its head, on which they would
		// go on hearing how it stands.
		if err := p.Node.Unsubscribe(id.String(), e.RoutingKey); err != nil {
			return err
		}
		return p.Node.Unsubscribe(id.String(), "head:"+strings.TrimPrefix(e.RoutingKey, "channel:"))
	case e.MessageType == string(chat.ChannelMadePrivate):
		return p.madePrivate(e)
	}
	return nil
}

// KitNode adapts rho-kit's node to publishing.
type KitNode struct{ Node *kitcentrifuge.Node }

// Publish implements publishing: data to everyone subscribed to channel.
func (n KitNode) Publish(channel string, data []byte) error {
	_, err := n.Node.Publish(channel, data)
	return err
}

// Unsubscribe implements publishing: the person's connections leave
// channel.
func (n KitNode) Unsubscribe(userID, channel string) error {
	return n.Node.Underlying().Unsubscribe(userID, channel)
}

// Resubscribe unsubscribes everyone with code 2500 (insufficient):
// centrifuge clients take a code from 2500 to 2999 as a reason to
// subscribe again.
func (n KitNode) Resubscribe(channel string) error {
	return n.Node.Underlying().Unsubscribe("", channel, gocentrifuge.WithUnsubscribeAllUsers(true),
		gocentrifuge.WithCustomUnsubscribe(gocentrifuge.Unsubscribe{Code: gocentrifuge.UnsubscribeCodeInsufficient, Reason: "access changed"}))
}
