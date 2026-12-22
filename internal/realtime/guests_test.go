// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package realtime

import (
	"context"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/outbox"
	kitcentrifuge "github.com/bds421/rho-kit/realtime/centrifuge/v2"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// A guest subscribes to its user channel and the conversations chat lets
// it read, and to nothing of the whole workspace (docs/explanation/guests.md).
func TestAGuestSubscribesOnlyToItsConversations(t *testing.T) {
	t.Parallel()
	gus, mine, public := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	rule := allowAll()
	rule.readable = func(_ context.Context, _, channel uuid.UUID) error {
		if channel == mine {
			return nil
		}
		return chat.ErrNotFound // chat reads a guest no public channel it is not in
	}
	rule.guests = func(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) { return ids, nil }
	for channel, allowed := range map[string]bool{
		chat.UserTopic(gus):       true,
		chat.ChannelTopic(mine):   true,
		chat.ChannelTopic(public): false,
		chat.PublicChannels:       false,
		identity.DirectoryTopic:   false,
	} {
		err := rule.subscribeRule(t.Context(), kitcentrifuge.ChannelAuthEvent{UserID: gus.String(), Channel: channel})
		if (err == nil) != allowed {
			t.Errorf("%s: allowed = %v, want %v", channel, err == nil, allowed)
		}
	}
	rule.guests = func(context.Context, []uuid.UUID) ([]uuid.UUID, error) { return nil, errors.New("identity down") }
	if err := rule.subscribeRule(t.Context(), kitcentrifuge.ChannelAuthEvent{UserID: gus.String(), Channel: chat.PublicChannels}); err == nil {
		t.Error("an unknown role subscribed to the public list")
	}
}

// guest.admitted adds the guest to its channels; role.changed and a
// guest's member.added reconnect the account, another member's does not,
// nor a member.added that names nobody.
func TestThePublisherAdmitsAndReconnectsGuests(t *testing.T) {
	t.Parallel()
	gus, bob := uuid.NewV7(), uuid.NewV7()
	var admitted, reconnected []uuid.UUID
	p := Publisher{Node: &recordingNode{},
		Admitted:  func(_ context.Context, id uuid.UUID) error { admitted = append(admitted, id); return nil },
		Reconnect: func(_ context.Context, id uuid.UUID) { reconnected = append(reconnected, id) },
		Guests: func(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
			return slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { return id != gus }), nil
		},
	}
	channel := uuid.NewV7()
	publish := func(e identity.Event) {
		t.Helper()
		payload, err := e.Payload()
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Publish(t.Context(), outbox.Entry{Topic: "realtime", RoutingKey: e.Topic, MessageType: string(e.Type), Payload: payload}); err != nil {
			t.Fatalf("%s: %v", e.Type, err)
		}
	}
	publish(identity.GuestAdmittedEvent(gus))
	publish(identity.RoleChangedEvent(bob))
	for _, id := range []uuid.UUID{gus, bob} {
		publish(identity.Event{Type: identity.EventType(chat.MemberAdded), Topic: chat.ChannelTopic(channel), UserID: id})
	}
	added := outbox.Entry{Topic: "realtime", RoutingKey: chat.ChannelTopic(channel), MessageType: string(chat.MemberAdded), Payload: []byte(`{}`)}
	err := p.Publish(t.Context(), added)
	if err != nil {
		t.Errorf("a member.added naming nobody: %v", err)
	}
	if !slices.Equal(admitted, []uuid.UUID{gus}) || !slices.Equal(reconnected, []uuid.UUID{bob, gus}) {
		t.Errorf("admitted %v, reconnected %v", admitted, reconnected)
	}
}
