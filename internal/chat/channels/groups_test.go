// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package channels_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

func TestAddingAGroupAddsItsMembersOnce(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	bob, bobID := h.Member()
	_, carlaID := h.Member()
	backend := uuid.NewV7()
	h.Service.SetGroups(chattest.Groups{backend: {adaID, bobID, carlaID}, uuid.NewV7(): nil})
	c := h.Channel(ada, "backend", chat.KindPrivate)
	if _, err := h.Channels.AddGroup(bob, c.ID, backend); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("an outsider adds to a private channel: %v", err)
	}
	if _, err := h.Channels.AddGroup(ada, c.ID, uuid.NewV7()); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("an unknown group: %v", err)
	}
	if _, err := h.Channels.AddMember(ada, c.ID, bobID); err != nil {
		t.Fatal(err)
	}
	added, err := h.Channels.AddGroup(ada, c.ID, backend)
	if err != nil || len(added) != 1 || added[0].UserID != carlaID || added[0].Role != chat.RoleMember {
		t.Fatalf("added %+v, %v: only Carla was no member", added, err)
	}
	if e := h.Audit.Entries(); e[len(e)-1].Action != audit.MemberAdded || e[len(e)-1].Details["group"] != backend.String() {
		t.Errorf("audit %+v", e[len(e)-1])
	}
	if again, err := h.Channels.AddGroup(bob, c.ID, backend); err != nil || len(again) != 0 {
		t.Errorf("again: %+v, %v", again, err)
	}
	direct, err := h.Channels.OpenDirect(ada, []uuid.UUID{bobID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Channels.AddGroup(ada, direct.ID, backend); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a direct conversation: %v", err)
	}
}

// staleMembers answers MembersOfChannel without late, as a read made
// just before late joined would.
type staleMembers struct {
	*chattest.Store
	late uuid.UUID
}

func (s staleMembers) MembersOfChannel(ctx context.Context, channelID uuid.UUID) ([]chat.Member, error) {
	members, err := s.Store.MembersOfChannel(ctx, channelID)
	return slices.DeleteFunc(members, func(m chat.Member) bool { return m.UserID == s.late }), err
}

func TestAddingAGroupAnnouncesOnlyWhomItAdded(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	_, carlaID := h.Member()
	backend := uuid.NewV7()
	h.Service.SetGroups(chattest.Groups{backend: {bobID, carlaID}})
	c := h.Channel(ada, "general", chat.KindPublic)
	// Bob joins between AddGroup's read of the members and its insert.
	if _, err := h.Channels.Join(bob, c.ID); err != nil {
		t.Fatal(err)
	}
	stale := channels.New(h.Service, staleMembers{h.Store, bobID})
	h.Store.Events()
	before := len(h.Audit.Entries())
	added, err := stale.AddGroup(ada, c.ID, backend)
	if err != nil || len(added) != 1 || added[0].UserID != carlaID {
		t.Fatalf("added %+v, %v: only Carla", added, err)
	}
	got := chattest.Topics(h.Store.Events())
	if !slices.Equal(got, []string{"member.added " + chat.ChannelTopic(c.ID), "channels.changed " + chat.UserTopic(carlaID)}) {
		t.Errorf("events %v: none for Bob, who joined himself", got)
	}
	if entries := h.Audit.Entries()[before:]; len(entries) != 1 || entries[0].Target != "channels/"+c.ID.String()+"/members/"+carlaID.String() {
		t.Errorf("audit %+v: only Carla's", entries)
	}
}

// A large group is added a few people at a time, so posting in the
// channel goes on meanwhile; a failure keeps those added before it, and
// adding the group again adds the rest.
func TestALargeGroupIsAddedAFewAtATime(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	backend := uuid.NewV7()
	var people []uuid.UUID
	for range 2*channels.AtOnce + 1 {
		_, id := h.Member()
		people = append(people, id)
	}
	h.Service.SetGroups(chattest.Groups{backend: people})
	c := h.Channel(ada, "backend", chat.KindPrivate)
	holds := 0
	h.Store.OnLock(func(_ chat.Store, id uuid.UUID) {
		if id == c.ID {
			holds++
		}
	})
	added, err := h.Channels.AddGroup(ada, c.ID, backend)
	if err != nil || len(added) != len(people) {
		t.Fatalf("added %d, %v; want %d", len(added), err, len(people))
	}
	if holds != 3 {
		t.Errorf("the channel was held %d times, want 3", holds)
	}
}
