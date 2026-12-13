// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package realtime

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/outbox"
	kitcentrifuge "github.com/bds421/rho-kit/realtime/centrifuge/v2"
	gocentrifuge "github.com/centrifugal/centrifuge"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/changes"
)

// The head topics of connections (ADR 0032): which a connection holds as
// it opens and after each token refresh, and how the connections of a
// person who joined a large conversation come to follow its head.

// MaxHeadTopics is how many head topics a connection holds, and
// maxTopics how many topics in all: centrifuge ends a connection the
// server subscribes past that, so it lies above the head topics, the
// account's own and what the connection subscribes to itself.
const (
	MaxHeadTopics = changes.MaxHeadTopics
	maxTopics     = MaxHeadTopics + MaxOwnSubscriptions + 50
)

// ownTopics are the topics the server subscribes a connection to as it
// opens and keeps it subscribed to at each token refresh, with no
// subscribe of the client: the account's own, on which it hears what
// concerns it and how its small conversations stand, and the head topics
// of its large ones (heads). A connection of a key limited to channels
// has no topic of its own, which names other channels (subscribeRule);
// heads are then its channels' head topics, whatever their size.
func ownTopics(user uuid.UUID, b binding, heads []uuid.UUID) []string {
	topics := make([]string, 0, len(heads)+1)
	if !b.reach.Limited() {
		topics = append(topics, chat.UserTopic(user))
	}
	for _, id := range heads {
		topics = append(topics, chat.HeadTopic(id))
	}
	return topics
}

// headsOf asks chat for the conversations whose head topic a connection
// of user follows; a limited key's reach narrows them to its channels.
func (r readers) headsOf(ctx context.Context, user uuid.UUID, b binding) ([]uuid.UUID, error) {
	if r.heads == nil {
		return nil, nil
	}
	var reach []uuid.UUID
	if b.reach.Limited() {
		reach = b.reach.Channels
	}
	return r.heads(ctx, user, reach)
}

// headFollower is the part of a connection its head topics are kept on.
type headFollower interface {
	Channels() []string
	Subscribe(channel string, recovery kitcentrifuge.SubscriptionRecovery) error
	Unsubscribe(channel string)
}

// followHeads sets an open connection's head topics to what read says
// they are: it subscribes the connection to those it lacks (a
// conversation that became large, or one the person joined) and ends
// those that are no more (one that became small, or one an event failed
// to end), so neither lasts longer than a token. A subscribe that fails
// is tried at the next refresh.
//
// A removal may commit between the read and a subscribe, and its own
// unsubscribe then finds no subscription to end. So the set is read once
// more after the subscribes, and what is no longer in it is ended: a
// removal that commits later still finds the subscription. Should chat
// not answer, the topics stay as they are until the next refresh.
func followHeads(c headFollower, read func() ([]uuid.UUID, error)) {
	heads, err := read()
	if err != nil {
		return
	}
	want := topicsOf(heads)
	for _, topic := range c.Channels() {
		if strings.HasPrefix(topic, "head:") && !want[topic] {
			c.Unsubscribe(topic)
		}
		delete(want, topic)
	}
	for topic := range want {
		_ = c.Subscribe(topic, kitcentrifuge.SubscriptionRecovery{Recovery: true})
	}
	trimHeads(c, read)
}

// trimHeads ends the head topics of a connection that read no longer
// names: after the connection was registered with those its connect
// policy read, and after followHeads subscribed it.
func trimHeads(c headFollower, read func() ([]uuid.UUID, error)) {
	heads, err := read()
	if err != nil {
		return
	}
	still := topicsOf(heads)
	for _, topic := range c.Channels() {
		if strings.HasPrefix(topic, "head:") && !still[topic] {
			c.Unsubscribe(topic)
		}
	}
}

func topicsOf(heads []uuid.UUID) map[string]bool {
	out := make(map[string]bool, len(heads))
	for _, id := range heads {
		out[chat.HeadTopic(id)] = true
	}
	return out
}

// PublishHead publishes how a large conversation stands on its head
// topic: the first at once, then the latest once per HeadInterval, so a
// busy conversation costs its members' connections one write per
// interval. Each replica coalesces what its relay publishes.
func (rt *Server) PublishHead(channel string, data []byte) error {
	return rt.coalesced.Publish(channel, data)
}

// headsRead reads the head topics of a connection's account anew, in the
// connection's context (what chat reads of the caller) for as long as
// ctx lasts.
func (r readers) headsRead(ctx context.Context, c kitcentrifuge.Connection) func() ([]uuid.UUID, error) {
	return func() ([]uuid.UUID, error) {
		user, err := uuid.Parse(c.UserID())
		if err != nil {
			return nil, err
		}
		read, cancel := context.WithCancelCause(c.Context())
		defer cancel(nil)
		stop := context.AfterFunc(ctx, func() { cancel(context.Cause(ctx)) })
		defer stop()
		return r.headsOf(read, user, bindingFrom(c.Context()))
	}
}

// followHeadOp names the notification by which the replicas are told
// that a person joined a large conversation.
const followHeadOp = "follow-head"

// FollowHead tells every replica that userID joined the large
// conversation channelID: each subscribes the account's connections it
// holds to the conversation's head topic (followHere). The notification
// is not acknowledged and may be lost under load; a connection it missed
// gets the topic at its next token refresh (followHeads).
func (rt *Server) FollowHead(userID, channelID uuid.UUID) error {
	return rt.Node.Underlying().Notify(followHeadOp, []byte(userID.String()+" "+channelID.String()), "")
}

// privateHeadOp names the notification by which the replicas are told
// that a conversation became private.
const privateHeadOp = "private-head"

// PrivateHead tells every replica that channelID became private: each ends
// the head subscriptions of the connections it holds whose person is no
// member (membersOnly), as the conversation's own topic ends for everyone
// (KitNode.Resubscribe). Members keep theirs. The notification is not
// acknowledged; a connection it missed loses the topic at its next token
// refresh (trimHeads), as heads come from membership alone.
func (rt *Server) PrivateHead(channelID uuid.UUID) error {
	return rt.Node.Underlying().Notify(privateHeadOp, []byte(channelID.String()), "")
}

// membersOnly ends the subscriptions to channelID's head topic of the
// connections this replica holds whose person is not a member
// (endNonMembers).
func (rt *Server) membersOnly(ctx context.Context, channelID uuid.UUID) {
	endNonMembers(rt.open.all(), chat.HeadTopic(channelID), func(users []uuid.UUID) ([]uuid.UUID, error) {
		return rt.Chats.MembersAmong(ctx, channelID, users)
	})
}

// headHolder is a connection whose head topics are kept, and its person.
type headHolder interface {
	headFollower
	UserID() string
}

// endNonMembers ends topic on the connections that hold it whose person
// among does not name, reading among once for all of them. Should it
// fail, every one ends, members' included: the token refresh brings the
// topic back to who is in.
func endNonMembers[C headHolder](conns []C, topic string, among func(users []uuid.UUID) ([]uuid.UUID, error)) {
	holding := map[uuid.UUID][]C{}
	for _, c := range conns {
		if id, err := uuid.Parse(c.UserID()); err == nil && slices.Contains(c.Channels(), topic) {
			holding[id] = append(holding[id], c)
		}
	}
	if len(holding) == 0 {
		return
	}
	members, err := among(slices.Collect(maps.Keys(holding)))
	for user, held := range holding {
		if err == nil && slices.Contains(members, user) {
			continue
		}
		for _, c := range held {
			c.Unsubscribe(topic)
		}
	}
}

// notified handles a notification of a replica, this one's included.
func (rt *Server) notified(e gocentrifuge.NotificationEvent) {
	if e.Op == privateHeadOp {
		if channelID, err := uuid.Parse(string(e.Data)); err == nil {
			// Beside the node's control messages: it asks chat.
			rt.beside("members only", channelID.String(), func(ctx context.Context) { rt.membersOnly(ctx, channelID) }, nil)
		}
		return
	}
	user, channel, ok := strings.Cut(string(e.Data), " ")
	userID, err := uuid.Parse(user)
	channelID, err2 := uuid.Parse(channel)
	if e.Op != followHeadOp || !ok || err != nil || err2 != nil {
		return
	}
	// Beside the node's control messages: it asks chat.
	rt.beside("follow head", userID.String(), func(ctx context.Context) {
		followHere(reaching(rt.open.of(user), channelID), chat.HeadTopic(channelID), func() (bool, error) {
			in, err := rt.Chats.MembersAmong(ctx, channelID, []uuid.UUID{userID})
			return len(in) > 0, err
		})
	}, nil)
}

// reaching keeps the connections whose credential reaches a conversation:
// a session's and an unlimited key's reach every one, a key limited to
// channels only its own, so one limited to other channels never gets the
// conversation's head topic.
func reaching[C interface {
	headFollower
	Context() context.Context
}](conns []C, channelID uuid.UUID) []headFollower {
	var out []headFollower
	for _, c := range conns {
		if bindingFrom(c.Context()).reach.Reaches(channelID) {
			out = append(out, c)
		}
	}
	return out
}

// followHere subscribes the connections this replica holds to a head
// topic and then reads whether their person is still in the conversation,
// ending the subscriptions if not. Both happen here, on the replica that
// holds the connections, in this order: a removal's unsubscribe reaches
// this replica on its own way, before or after the subscribes, and one
// that came before them found nothing to end. Read after the subscribes,
// the membership says whether such a removal committed; one that commits
// later sends its unsubscribe later. Should chat not answer, the topic
// goes: the token refresh brings it back to who is in.
func followHere(conns []headFollower, topic string, stillIn func() (bool, error)) {
	if len(conns) == 0 {
		return
	}
	for _, c := range conns {
		_ = c.Subscribe(topic, kitcentrifuge.SubscriptionRecovery{Recovery: true})
	}
	if in, err := stillIn(); err == nil && in {
		return
	}
	for _, c := range conns {
		c.Unsubscribe(topic)
	}
}

// openConnections are the connections this replica holds, by account and
// client, for what is done to an account's connections where they are.
type openConnections struct {
	mu     sync.Mutex
	byUser map[string]map[string]kitcentrifuge.Connection
}

func (o *openConnections) add(c kitcentrifuge.Connection) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.byUser[c.UserID()] == nil {
		o.byUser[c.UserID()] = map[string]kitcentrifuge.Connection{}
	}
	o.byUser[c.UserID()][c.ID()] = c
}

func (o *openConnections) remove(c kitcentrifuge.Connection) {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.byUser[c.UserID()], c.ID())
	if len(o.byUser[c.UserID()]) == 0 {
		delete(o.byUser, c.UserID())
	}
}

// find is the connection id of user's, if this replica holds it.
func (o *openConnections) find(user, id string) (kitcentrifuge.Connection, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	c, ok := o.byUser[user][id]
	return c, ok
}

func (o *openConnections) of(user string) []kitcentrifuge.Connection {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Collect(maps.Values(o.byUser[user]))
}

// all is every connection this replica holds.
func (o *openConnections) all() []kitcentrifuge.Connection {
	o.mu.Lock()
	defer o.mu.Unlock()
	var out []kitcentrifuge.Connection
	for _, conns := range o.byUser {
		out = slices.AppendSeq(out, maps.Values(conns))
	}
	return out
}

// madePrivate ends the subscriptions of a conversation made private: its
// own topic for everyone, who subscribe again under the subscribe rule,
// and its head topic for whoever is no member (PrivateHead).
func (p Publisher) madePrivate(e outbox.Entry) error {
	if err := p.Node.Resubscribe(e.RoutingKey); err != nil {
		return err
	}
	if p.PrivateHead == nil {
		return nil
	}
	id, err := uuid.Parse(strings.TrimPrefix(e.RoutingKey, "channel:"))
	if err != nil {
		return err
	}
	return p.PrivateHead(id)
}
