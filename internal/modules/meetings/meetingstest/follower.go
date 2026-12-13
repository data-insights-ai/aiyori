// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package meetingstest

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
)

// FollowScope is the fake tool's scope for its calls' transcripts.
const FollowScope = "transcripts"

// following is what the fake tool keeps as a meetings.Follower: the
// subscriptions it made, which last Lifetime from Clock, and the calls'
// transcripts by their name.
type following struct {
	// CallTranscripts answer CallTranscript by the transcript's name.
	CallTranscripts map[string]CallTranscript
	// Lifetime is how long a subscription lasts from Clock's now.
	Lifetime time.Duration
	Clock    func() time.Time
	// FollowFail answers every subscription and renewal, when set.
	FollowFail    error
	subscriptions map[string]FakeSubscription
	renewals      int
}

// CallTranscript is a call's transcript: the space it is of.
type CallTranscript struct {
	Space      string
	Transcript meetings.Transcript
}

// FakeSubscription is a subscription the fake tool made.
type FakeSubscription struct {
	meetings.Subscription
	Space, Topic, User string
}

// FollowScope implements meetings.Follower.
func (m *Tool) FollowScope() string { return FollowScope }

// CheckPush implements meetings.Follower as Google checks its own, in
// short: a topic with /topics/ and a service account's email.
func (m *Tool) CheckPush(p meetings.Push) error {
	if !strings.Contains(p.Topic, "/topics/") {
		return meetings.Invalid("pubsubTopic", "a topic's full name")
	}
	if !strings.HasSuffix(p.Account, ".gserviceaccount.com") {
		return meetings.Invalid("pushServiceAccount", "a service account's email")
	}
	return nil
}

// Subscribe implements meetings.Follower: one subscription per person and
// space, as Google keeps.
func (m *Tool) Subscribe(_ context.Context, as meetings.Actor, space, topic string) (meetings.Subscription, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	user, ok := m.Users[as.Access]
	switch {
	case !ok:
		return meetings.Subscription{}, meetings.ErrGrantRefused
	case m.FollowFail != nil:
		return meetings.Subscription{}, m.FollowFail
	}
	for _, s := range m.subscriptions {
		if s.Space == space && s.User == user && s.Expires.After(m.Clock()) {
			return s.Subscription, nil
		}
	}
	s := FakeSubscription{Space: space, Topic: topic, User: user}
	s.Name, s.Expires = fmt.Sprintf("subscriptions/s%d", len(m.subscriptions)+1), m.Clock().Add(m.Lifetime)
	m.subscriptions[s.Name] = s
	return s.Subscription, nil
}

// Renew implements meetings.Follower: a subscription that lapsed is gone.
func (m *Tool) Renew(_ context.Context, as meetings.Actor, name string) (meetings.Subscription, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.subscriptions[name]
	switch {
	case m.Users[as.Access] == "":
		return meetings.Subscription{}, meetings.ErrGrantRefused
	case m.FollowFail != nil:
		return meetings.Subscription{}, m.FollowFail
	case !ok || !s.Expires.After(m.Clock()):
		return meetings.Subscription{}, meetings.ErrNotFound
	}
	m.renewals++
	s.Expires = m.Clock().Add(m.Lifetime)
	m.subscriptions[name] = s
	return s.Subscription, nil
}

// CallTranscript implements meetings.Follower.
func (m *Tool) CallTranscript(_ context.Context, as meetings.Actor, space, name string) (meetings.Transcript, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.CallTranscripts[name]
	switch {
	case m.Users[as.Access] == "":
		return meetings.Transcript{}, meetings.ErrGrantRefused
	case m.Fail != nil:
		return meetings.Transcript{}, m.Fail
	case !ok:
		return meetings.Transcript{}, meetings.ErrNoTranscript
	case t.Space != space:
		return meetings.Transcript{}, meetings.ErrOtherMeeting
	}
	return t.Transcript, nil
}

// Subscriptions returns the subscriptions made, by name.
func (m *Tool) Subscriptions() []FakeSubscription {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.SortedFunc(maps.Values(m.subscriptions), func(a, b FakeSubscription) int { return a.Expires.Compare(b.Expires) })
}

// Renewals counts the renewals so far.
func (m *Tool) Renewals() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.renewals
}

var _ meetings.Follower = (*Tool)(nil)

func newFollowing() following {
	return following{CallTranscripts: map[string]CallTranscript{}, subscriptions: map[string]FakeSubscription{}, Lifetime: 7 * 24 * time.Hour, Clock: time.Now}
}
