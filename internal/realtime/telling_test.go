// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package realtime

import (
	"context"
	"encoding/json/v2"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	rhooutbox "github.com/bds421/rho-kit/infra/v2/outbox"
	kitcentrifuge "github.com/bds421/rho-kit/realtime/centrifuge/v2"
	gocentrifuge "github.com/centrifugal/centrifuge"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/changes"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify/waiting"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// postedIn is the change of a message posted in channel that is news.
func postedIn(channel uuid.UUID) chat.Event {
	return chat.Event{Type: chat.MessagePosted, Topic: chat.ChannelTopic(channel), ChannelID: channel, News: true}
}

// entryOf is the outbox entry of a change of a conversation that stands
// at head after it, as chat's store writes it.
func entryOf(t *testing.T, e chat.Event, head chat.Advance) rhooutbox.Entry {
	t.Helper()
	e.Seq = head.Seq
	payload, err := e.Payload()
	if err != nil {
		t.Fatal(err)
	}
	entry := rhooutbox.Entry{Topic: outbox.Realtime, RoutingKey: e.Topic, MessageType: string(e.Type), Payload: payload}
	if headers := changes.Headers(e, head); headers != nil {
		if entry.Headers, err = json.Marshal(headers); err != nil {
			t.Fatal(err)
		}
	}
	return entry
}

// Members who do not look at a conversation hear how it stands on their
// own topics, and only when what a list shows of it changed.
func TestMembersAreToldHowTheirConversationStands(t *testing.T) {
	t.Parallel()
	node := &recordingNode{}
	channel, ada, bob, message := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	asked := 0
	p := Publisher{Node: node, Members: func(_ context.Context, id uuid.UUID) ([]uuid.UUID, error) {
		asked++
		if id != channel {
			t.Errorf("asked for the members of %s", id)
		}
		return []uuid.UUID{ada, bob}, nil
	}}
	posted := chat.Event{Type: chat.MessagePosted, Topic: chat.ChannelTopic(channel), ChannelID: channel, MessageID: message, News: true}
	head := chat.Advance{Seq: 7, LastMsgSeq: 7, LastBroadcastSeq: 3, LastMetaSeq: 5}
	if err := p.Publish(t.Context(), entryOf(t, posted, head)); err != nil {
		t.Fatal(err)
	}
	advanced := ` {"channelId":"` + channel.String() + `","lastBroadcastSeq":3,"lastMetaSeq":5,"lastMsgSeq":7,"seq":7,"type":"channel.advanced"}`
	want := []string{chat.UserTopic(ada) + advanced, chat.UserTopic(bob) + advanced}
	// On the conversation's head too, which a key limited to it follows.
	want = append([]string{chat.HeadTopic(channel) + advanced}, want...)
	if len(node.published) != 4 || node.published[0][:len(posted.Topic)] != posted.Topic || !slices.Equal(node.published[1:], want) {
		t.Errorf("published %v, want the change on the conversation's topic and %v", node.published, want)
	}

	// A reaction changes nothing a list shows: only the conversation's topic.
	node.published = nil
	reacted := chat.Event{Type: chat.ReactionAdded, Topic: chat.ChannelTopic(channel), ChannelID: channel, MessageID: message}
	if err := p.Publish(t.Context(), entryOf(t, reacted, chat.Advance{Seq: 8, LastMsgSeq: 7})); err != nil {
		t.Fatal(err)
	}
	if len(node.published) != 1 || asked != 1 {
		t.Errorf("a reaction published %v and asked for the members %d times", node.published, asked)
	}

	// A member the broker did not reach: the relay sends the entry again.
	node.unreachable = []string{chat.UserTopic(bob)}
	if err := p.Publish(t.Context(), entryOf(t, posted, head)); err == nil {
		t.Error("a member was not told and the entry counts as sent")
	}
}

// The followers of a thread hear that it got news, on their own topics.
func TestAThreadsFollowersAreToldOfItsNews(t *testing.T) {
	t.Parallel()
	node := &recordingNode{}
	channel, root, reply, ada := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	p := Publisher{Node: node,
		Members: func(context.Context, uuid.UUID) ([]uuid.UUID, error) {
			t.Error("a reply that stays in its thread told the members")
			return nil, nil
		},
		Followers: func(_ context.Context, in, id uuid.UUID) ([]uuid.UUID, error) {
			if id != root || in != channel {
				t.Errorf("asked for the followers of %s in %s", id, in)
			}
			return []uuid.UUID{ada}, nil
		}}
	replied := chat.Event{Type: chat.MessagePosted, Topic: chat.ChannelTopic(channel), ChannelID: channel, MessageID: reply, ThreadRootID: root, ThreadNews: true}
	if err := p.Publish(t.Context(), entryOf(t, replied, chat.Advance{Seq: 9})); err != nil {
		t.Fatal(err)
	}
	want := chat.UserTopic(ada) + ` {"channelId":"` + channel.String() + `","threadRootId":"` + root.String() + `","type":"thread.advanced"}`
	if len(node.published) != 2 || node.published[1] != want {
		t.Errorf("published %v, want %s", node.published, want)
	}
}

// A connection gets its account's own topic from the server; one of a key
// limited to channels gets none.
func TestAConnectionIsSubscribedToItsOwnTopic(t *testing.T) {
	t.Parallel()
	_, claimsOf := testTokens(t)
	user := uuid.NewV7()
	rule := allowAll()
	session := identity.Principal{UserID: user, Role: identity.RoleMember, SessionID: uuid.NewV7()}
	reply, err := rule.connectPolicy(t.Context(), gocentrifuge.ConnectEvent{}, claimsOf(session))
	if err != nil || !slices.Equal(reply.Subscriptions, []string{chat.UserTopic(user)}) {
		t.Errorf("a session's connection: %v, %v, want its own topic", reply.Subscriptions, err)
	}
	key := identity.Principal{UserID: user, Role: identity.RoleMember, KeyID: uuid.NewV7()}
	if reply, err := rule.connectPolicy(t.Context(), gocentrifuge.ConnectEvent{}, claimsOf(key)); err != nil || len(reply.Subscriptions) != 1 {
		t.Errorf("a key's connection: %v, %v, want its own topic", reply.Subscriptions, err)
	}
	// The own topic names other channels than a limited key's.
	key.Channels = []uuid.UUID{uuid.NewV7()}
	if reply, err := rule.connectPolicy(t.Context(), gocentrifuge.ConnectEvent{}, claimsOf(key)); err != nil || len(reply.Subscriptions) != 0 {
		t.Errorf("a limited key's connection: %v, %v, want none", reply.Subscriptions, err)
	}
}

// Telling many people is what fails most easily: a removed member's
// subscription still ends and the modules still get the entry, and the
// relay sends it again for the telling alone.
func TestAFailedTellingKeepsNeitherASubscriptionNorAModuleWaiting(t *testing.T) {
	t.Parallel()
	channel, removed, ada := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	node := &recordingNode{unreachable: []string{chat.UserTopic(ada)}}
	handed := 0
	p := Publisher{Node: node,
		Members: func(context.Context, uuid.UUID) ([]uuid.UUID, error) { return []uuid.UUID{ada}, nil },
		Hand:    func(context.Context, rhooutbox.Entry) error { handed++; return nil },
	}
	left := chat.Event{Type: chat.MemberRemoved, Topic: chat.ChannelTopic(channel), ChannelID: channel, UserID: removed, Meta: true}
	if err := p.Publish(t.Context(), entryOf(t, left, chat.Advance{Seq: 4, LastMetaSeq: 4})); err == nil {
		t.Fatal("a member was not told and the entry counts as sent")
	}
	if want := removed.String() + " " + left.Topic; !slices.Contains(node.unsubscribed, want) {
		t.Errorf("unsubscribed %v, want the removed member's subscription ended", node.unsubscribed)
	}
	if handed != 1 {
		t.Errorf("the modules were handed the entry %d times, want once", handed)
	}
}

// The modules' jobs and the telling run at once, so a message costs the
// relay the longer of the two and not their sum: here each waits until
// the other has begun. A failed handing still sends the entry again.
func TestTheModulesAreHandedAnEntryWhileItsMembersAreTold(t *testing.T) {
	t.Parallel()
	channel, ada := uuid.NewV7(), uuid.NewV7()
	handing, telling := make(chan struct{}), make(chan struct{})
	both := func(mine, theirs chan struct{}) error {
		close(mine)
		select {
		case <-theirs:
			return nil
		case <-t.Context().Done():
			return t.Context().Err()
		}
	}
	lost := errors.New("job queue unreachable")
	p := Publisher{Node: &recordingNode{},
		Members: func(context.Context, uuid.UUID) ([]uuid.UUID, error) { return []uuid.UUID{ada}, both(telling, handing) },
		Hand:    func(context.Context, rhooutbox.Entry) error { return errors.Join(both(handing, telling), lost) },
	}
	posted := entryOf(t, postedIn(channel), chat.Advance{Seq: 1, LastMsgSeq: 1})
	if err := p.Publish(t.Context(), posted); !errors.Is(err, lost) {
		t.Errorf("Publish = %v, want the failed handing, so the relay sends the entry again", err)
	}
}

// Who is told is said only by a change on a conversation's own topic:
// the same headers on any other message tell nobody.
func TestHeadersOnAnotherTopicTellNobody(t *testing.T) {
	t.Parallel()
	node := &recordingNode{}
	p := Publisher{Node: node, Members: func(context.Context, uuid.UUID) ([]uuid.UUID, error) {
		t.Error("the members were asked for")
		return nil, nil
	}}
	channel, ada := uuid.NewV7(), uuid.NewV7()
	forged := entryOf(t, postedIn(channel), chat.Advance{Seq: 1, LastMsgSeq: 1})
	for _, key := range []string{chat.UserTopic(ada), chat.PublicChannels, "channel:not-an-id"} {
		forged.RoutingKey = key
		if err := p.Publish(t.Context(), forged); err != nil {
			t.Errorf("%s: %v", key, err)
		}
	}
	if len(node.published) != 3 {
		t.Errorf("published %v, want each message on its own topic alone", node.published)
	}
}

// A large conversation is told once, on its head topic and coalesced, and
// not to each member; for a token lifetime after it became large both
// ways, so nobody misses it before their connection has the head topic.
func TestALargeConversationIsToldOnItsHeadAlone(t *testing.T) {
	t.Parallel()
	channel, ada := uuid.NewV7(), uuid.NewV7()
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	var coalesced []string
	asked := 0
	node := &recordingNode{}
	p := Publisher{Node: node, Lifetime: 10 * time.Minute, Now: func() time.Time { return now },
		Members: func(context.Context, uuid.UUID) ([]uuid.UUID, error) { asked++; return []uuid.UUID{ada}, nil },
		Coalesced: func(topic string, _ []byte) error {
			coalesced = append(coalesced, topic)
			return nil
		}}
	posted := postedIn(channel)
	tell := func(since time.Time) {
		t.Helper()
		node.published, coalesced, asked = nil, nil, 0
		head := chat.Advance{Seq: 9, LastMsgSeq: 9, Large: true, LargeSince: since}
		if err := p.Publish(t.Context(), entryOf(t, posted, head)); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(coalesced, []string{chat.HeadTopic(channel)}) {
			t.Errorf("coalesced %v, want the conversation's head", coalesced)
		}
	}
	// Large for long: the head alone, and nobody asks for 100,000 members.
	tell(now.Add(-time.Hour))
	if asked != 0 || len(node.published) != 1 {
		t.Errorf("asked for the members %d times and published %v, want only the change itself", asked, node.published)
	}
	// Large since a moment ago: each member as well.
	tell(now.Add(-time.Minute))
	if asked != 1 || len(node.published) != 2 || node.published[1][:len(chat.UserTopic(ada))] != chat.UserTopic(ada) {
		t.Errorf("asked %d times and published %v, want the member told too", asked, node.published)
	}
}

// The replicas are told of a member added to a large conversation, so
// each subscribes the connections it holds; nobody reconnects, and in a
// small one nobody is told.
func TestTheReplicasAreToldOfANewMemberOfALargeConversation(t *testing.T) {
	t.Parallel()
	channel, bob := uuid.NewV7(), uuid.NewV7()
	var told [][2]uuid.UUID
	p := Publisher{Node: &recordingNode{}, Coalesced: func(string, []byte) error { return nil },
		Reconnect: func(context.Context, uuid.UUID) { t.Error("the new member's connections were ended") },
		FollowHead: func(user, in uuid.UUID) error {
			told = append(told, [2]uuid.UUID{user, in})
			return nil
		}}
	added := chat.Event{Type: chat.MemberAdded, Topic: chat.ChannelTopic(channel), ChannelID: channel, UserID: bob, Meta: true}
	for _, large := range []bool{false, true} {
		head := chat.Advance{Seq: 3, LastMetaSeq: 3, Large: large, LargeSince: time.Unix(1, 0)}
		if err := p.Publish(t.Context(), entryOf(t, added, head)); err != nil {
			t.Fatal(err)
		}
	}
	if len(told) != 1 || told[0] != [2]uuid.UUID{bob, channel} {
		t.Errorf("told %v, want the new member of the large conversation once", told)
	}
}

// Many members added to a conversation that has just become large: each
// is told on the head alone, not to every member, which would cost the
// square of the number added.
func TestABulkAddToALargeConversationTellsNoMemberEach(t *testing.T) {
	t.Parallel()
	channel := uuid.NewV7()
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	node := &recordingNode{}
	asked, coalesced := 0, 0
	p := Publisher{Node: node, Lifetime: 10 * time.Minute, Now: func() time.Time { return now },
		Members:   func(context.Context, uuid.UUID) ([]uuid.UUID, error) { asked++; return make([]uuid.UUID, 1000), nil },
		Coalesced: func(string, []byte) error { coalesced++; return nil }}
	head := chat.Advance{Seq: 3, LastMetaSeq: 3, Large: true, LargeSince: now.Add(-time.Second)} // both ways
	const added = 200
	for range added {
		e := chat.Event{Type: chat.MemberAdded, Topic: chat.ChannelTopic(channel), ChannelID: channel, UserID: uuid.NewV7(), Meta: true}
		if err := p.Publish(t.Context(), entryOf(t, e, head)); err != nil {
			t.Fatal(err)
		}
	}
	// Each change on the conversation's topic and on its head, and no more.
	if asked != 0 || coalesced != added || len(node.published) != added {
		t.Errorf("asked for the members %d times, %d on the head, %d other publishes; want 0, %d and %d", asked, coalesced, len(node.published), added, added)
	}
	// A message in the same window still reaches every member.
	posted := postedIn(channel)
	if err := p.Publish(t.Context(), entryOf(t, posted, head)); err != nil || asked != 1 {
		t.Errorf("a message while told both ways: %v, members asked for %d times", err, asked)
	}
}

// follower is a connection's topics, for followHeads.
type follower struct{ topics []string }

func (f *follower) Channels() []string { return slices.Clone(f.topics) }
func (f *follower) Subscribe(channel string, _ kitcentrifuge.SubscriptionRecovery) error {
	f.topics = append(f.topics, channel)
	return nil
}
func (f *follower) Unsubscribe(channel string) {
	f.topics = slices.DeleteFunc(f.topics, func(t string) bool { return t == channel })
}

// A removal that commits between the read of a connection's head topics
// and its subscription finds nothing to end: the second read ends it.
func TestAHeadTopicOfARemovedMemberDoesNotOutliveTheRace(t *testing.T) {
	t.Parallel()
	stays, left, small := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	// At a token refresh: removed from one between the read and the subscribe.
	c := &follower{topics: []string{"user:x", "channel:y", chat.HeadTopic(small)}}
	reads := 0
	followHeads(c, func() ([]uuid.UUID, error) {
		if reads++; reads == 1 {
			return []uuid.UUID{stays, left}, nil
		}
		return []uuid.UUID{stays}, nil
	})
	slices.Sort(c.topics)
	want := []string{"channel:y", chat.HeadTopic(stays), "user:x"}
	slices.Sort(want)
	if !slices.Equal(c.topics, want) || reads != 2 {
		t.Errorf("topics %v after %d reads, want %v", c.topics, reads, want)
	}
	// As a connection opens: removed between its connect policy's read and
	// its registration.
	opened := &follower{topics: []string{"user:x", chat.HeadTopic(stays), chat.HeadTopic(left)}}
	trimHeads(opened, func() ([]uuid.UUID, error) { return []uuid.UUID{stays}, nil })
	if want := []string{"user:x", chat.HeadTopic(stays)}; !slices.Equal(opened.topics, want) {
		t.Errorf("topics %v, want %v", opened.topics, want)
	}
	// Chat does not answer: nothing changes.
	trimHeads(opened, func() ([]uuid.UUID, error) { return nil, context.DeadlineExceeded })
	followHeads(opened, func() ([]uuid.UUID, error) { return nil, context.DeadlineExceeded })
	if len(opened.topics) != 2 {
		t.Errorf("topics %v after chat did not answer", opened.topics)
	}
}

// A connection gets the head topics of its account's large conversations
// as it opens; a key limited to channels those of its channels and no
// topic of its own.
func TestAConnectionIsSubscribedToItsHeadTopics(t *testing.T) {
	t.Parallel()
	_, claimsOf := testTokens(t)
	user, large, mine := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	rule := allowAll()
	rule.heads = func(_ context.Context, id uuid.UUID, reach []uuid.UUID) ([]uuid.UUID, error) {
		if id != user {
			t.Errorf("asked for the heads of %s", id)
		}
		if reach != nil {
			return reach, nil
		}
		return []uuid.UUID{large}, nil
	}
	session := identity.Principal{UserID: user, Role: identity.RoleMember, SessionID: uuid.NewV7()}
	reply, err := rule.connectPolicy(t.Context(), gocentrifuge.ConnectEvent{}, claimsOf(session))
	if want := []string{chat.UserTopic(user), chat.HeadTopic(large)}; err != nil || !slices.Equal(reply.Subscriptions, want) {
		t.Errorf("a session's connection: %v, %v, want %v", reply.Subscriptions, err, want)
	}
	key := identity.Principal{UserID: user, Role: identity.RoleMember, KeyID: uuid.NewV7(), Channels: []uuid.UUID{mine}}
	reply, err = rule.connectPolicy(t.Context(), gocentrifuge.ConnectEvent{}, claimsOf(key))
	if want := []string{chat.HeadTopic(mine)}; err != nil || !slices.Equal(reply.Subscriptions, want) {
		t.Errorf("a limited key's connection: %v, %v, want %v", reply.Subscriptions, err, want)
	}
	// Nobody subscribes to a head topic themselves.
	if err := rule.subscribeRule(reply.Context, kitcentrifuge.ChannelAuthEvent{UserID: user.String(), Channel: chat.HeadTopic(mine)}); err == nil {
		t.Error("a client subscribed to a head topic")
	}
	// Chat does not answer: no connection without its topics.
	rule.heads = func(context.Context, uuid.UUID, []uuid.UUID) ([]uuid.UUID, error) {
		return nil, context.DeadlineExceeded
	}
	if _, err := rule.connectPolicy(t.Context(), gocentrifuge.ConnectEvent{}, claimsOf(session)); err == nil {
		t.Error("a connection opened without its head topics")
	}
}

// On the replica that holds a new member's connections: they are
// subscribed to the head, and then whether the person is still in is
// read. A removal's unsubscribe reaches the replica on its own way, before
// the subscribes or between them and the read; either way the person
// does not keep the topic.
func TestOnTheHoldingReplicaARemovedMemberLosesTheHead(t *testing.T) {
	t.Parallel()
	topic := chat.HeadTopic(uuid.NewV7())
	tabs := func() (*follower, *follower) { return &follower{topics: []string{"user:x"}}, &follower{} }
	holds := func(f *follower) bool { return slices.Contains(f.topics, topic) }

	// Still in: both connections follow the head.
	a, b := tabs()
	followHere([]headFollower{a, b}, topic, func() (bool, error) {
		if !holds(a) || !holds(b) {
			t.Error("membership was read before the subscribes")
		}
		return true, nil
	})
	if !holds(a) || !holds(b) {
		t.Errorf("a member's connections: %v, %v", a.topics, b.topics)
	}

	// Removed, and the removal's unsubscribe came before the subscribes: it
	// found nothing, so the read ends what was subscribed since.
	a, b = tabs()
	followHere([]headFollower{a, b}, topic, func() (bool, error) { return false, nil })
	if holds(a) || holds(b) || !slices.Equal(a.topics, []string{"user:x"}) {
		t.Errorf("after a removal that came first: %v, %v", a.topics, b.topics)
	}

	// The removal's unsubscribe lands between the subscribes and the read.
	a, b = tabs()
	followHere([]headFollower{a, b}, topic, func() (bool, error) {
		a.Unsubscribe(topic)
		b.Unsubscribe(topic)
		return false, nil
	})
	if holds(a) || holds(b) {
		t.Errorf("after a removal that landed in between: %v, %v", a.topics, b.topics)
	}

	// Chat does not answer: the topic goes, the token refresh brings it back.
	a, b = tabs()
	followHere([]headFollower{a, b}, topic, func() (bool, error) { return false, context.DeadlineExceeded })
	if holds(a) || holds(b) {
		t.Errorf("without an answer: %v, %v", a.topics, b.topics)
	}
	// No connection here: chat is not asked.
	followHere(nil, topic, func() (bool, error) {
		t.Error("membership was read for no connection")
		return false, nil
	})
}

// bound is a connection with the binding its token gave it.
type bound struct {
	follower
	binding binding
}

func (b *bound) Context() context.Context {
	return context.WithValue(context.Background(), bindingKey{}, b.binding)
}

// Of an account's connections on a replica, those whose credential
// reaches the conversation follow its head: a session's, an unlimited
// key's and a key's limited to channels that include it; never a key's
// limited to other channels.
func TestOnlyConnectionsThatReachAConversationFollowItsHead(t *testing.T) {
	t.Parallel()
	channel, other := uuid.NewV7(), uuid.NewV7()
	key := func(channels ...uuid.UUID) binding {
		return binding{key: uuid.NewV7(), reach: identity.Principal{Channels: channels}}
	}
	session := &bound{binding: binding{session: uuid.NewV7()}}
	unlimited := &bound{binding: binding{key: uuid.NewV7()}}
	within := &bound{binding: key(other, channel)}
	elsewhere := &bound{binding: key(other)}
	topic := chat.HeadTopic(channel)
	followHere(reaching([]*bound{session, elsewhere, within, unlimited}, channel), topic, func() (bool, error) { return true, nil })
	for name, c := range map[string]*bound{"a session": session, "an unlimited key": unlimited, "a key limited to it": within} {
		if !slices.Contains(c.topics, topic) {
			t.Errorf("%s does not follow the head", name)
		}
	}
	if len(elsewhere.topics) != 0 {
		t.Errorf("a key limited to other channels follows %v", elsewhere.topics)
	}
}

// An event for the admins, written once, reaches each admin listed now on
// their own topic, and nobody on the admins' topic itself.
func TestTheAdminsAreToldWhatIsForThem(t *testing.T) {
	t.Parallel()
	node := &recordingNode{}
	ada, bob := uuid.NewV7(), uuid.NewV7()
	p := Publisher{Node: node, Admins: func(context.Context) ([]uuid.UUID, error) { return []uuid.UUID{ada, bob}, nil }}
	hint := chat.Event{Type: chat.StatisticsChanged, Topic: identity.AdminsTopic}
	if err := p.Publish(t.Context(), entryOf(t, hint, chat.Advance{})); err != nil {
		t.Fatal(err)
	}
	payload := ` {"type":"statistics.changed"}`
	if want := []string{chat.UserTopic(ada) + payload, chat.UserTopic(bob) + payload}; !slices.Equal(node.published, want) {
		t.Errorf("published %v, want %v", node.published, want)
	}

	p.Admins = func(context.Context) ([]uuid.UUID, error) { return nil, errors.New("identity down") }
	if err := p.Publish(t.Context(), entryOf(t, hint, chat.Advance{})); err == nil {
		t.Error("the admins were not listed and the entry counts as sent")
	}
}

// What everyone who posts in a conversation decides (a suggested edit, a
// workflow's first write) reaches the members of a small one on their own
// topics, as "Waiting for you" shows it on another page.
func TestMembersAreToldOfAProposalInTheirConversation(t *testing.T) {
	t.Parallel()
	node := &recordingNode{}
	channel, ada, bob := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	p := Publisher{Node: node, MembersIfSmall: func(_ context.Context, id uuid.UUID) ([]uuid.UUID, error) {
		if id != channel {
			t.Errorf("asked for the members of %s", id)
		}
		return []uuid.UUID{ada, bob}, nil
	}}
	payload := `{"channelId":"` + channel.String() + `","type":"proposals.changed"}`
	entry := rhooutbox.Entry{
		Topic: outbox.Realtime, RoutingKey: chat.ChannelTopic(channel), MessageType: waiting.EventChanged, Payload: []byte(payload),
	}
	if err := p.Publish(t.Context(), entry); err != nil {
		t.Fatal(err)
	}
	want := []string{chat.ChannelTopic(channel) + " " + payload, chat.UserTopic(ada) + " " + payload, chat.UserTopic(bob) + " " + payload}
	if !slices.Equal(node.published, want) {
		t.Errorf("published %v, want %v", node.published, want)
	}

	// One person's proposal is on their topic already.
	node.published = nil
	entry.RoutingKey = chat.UserTopic(ada)
	if err := p.Publish(t.Context(), entry); err != nil {
		t.Fatal(err)
	}
	if len(node.published) != 1 {
		t.Errorf("published %v, want it on ada's topic alone", node.published)
	}
}
