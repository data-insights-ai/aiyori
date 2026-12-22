// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package grouplinks_test

import (
	"context"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

// crowd puts n new people into a new group.
func (h *harness) crowd(n int) (group uuid.UUID, people []uuid.UUID) {
	group = uuid.NewV7()
	for range n {
		_, id := h.Member()
		people = append(people, id)
	}
	h.groups[group] = people
	return group, people
}

// A removal by hand holds the channel and then notes itself; a link
// forgets such notes in the same order, so neither waits for the other.
func TestALinkForgetsRemovalsByHandInTheChannelsLock(t *testing.T) {
	h := newHarness(t)
	owner, _ := h.Member()
	group, people := h.crowd(channels.AtOnce + 1)
	c := h.Channel(owner, "ops", chat.KindPrivate)
	last := people[len(people)-1]
	if _, err := h.Channels.AddMember(owner, c.ID, last); err != nil {
		t.Fatal(err)
	}
	if err := h.Channels.RemoveMember(owner, c.ID, last); err != nil {
		t.Fatal(err)
	}
	h.by.Creators[group] = ownerOf(t, h, c.ID)
	locked := false
	h.Store.OnLock(func(tx chat.Store, channelID uuid.UUID) {
		if _, noted, err := tx.(*chattest.Store).RemovedByHand(t.Context(), channelID, last); !locked && (err != nil || !noted) {
			t.Errorf("the removal was forgotten before the channel was held: %v, %v", noted, err)
		}
		locked = true
	})
	if _, err := h.links.Link(owner, c.ID, group, false); err != nil {
		t.Fatal(err)
	}
	h.Store.OnLock(nil)
	if _, noted, err := h.Store.RemovedByHand(t.Context(), c.ID, last); err != nil || noted || !locked {
		t.Errorf("after the link the removal by hand still counts: %v, %v", noted, err)
	}
}

func ownerOf(t *testing.T, h *harness, channelID uuid.UUID) uuid.UUID {
	t.Helper()
	members, err := h.Store.MembersOfChannel(t.Context(), channelID)
	if err != nil {
		t.Fatal(err)
	}
	return members[slices.IndexFunc(members, func(m chat.Member) bool { return m.Role == chat.RoleOwner })].UserID
}

// An unlink that commits just before a link of the same group holds the
// channel took the people out: the link brings them in again.
func TestALinkBringsInWhomAnUnlinkTookOutMeanwhile(t *testing.T) {
	h := newHarness(t)
	owner, _ := h.Member()
	group, people := h.crowd(1)
	c := h.Channel(owner, "ops", chat.KindPublic)
	if _, err := h.links.Link(owner, c.ID, group, false); err != nil {
		t.Fatal(err)
	}
	first := true
	h.Store.OnLock(func(tx chat.Store, channelID uuid.UUID) {
		if !first {
			return
		}
		first = false
		store := tx.(*chattest.Store)
		if err := store.DeleteMember(t.Context(), channelID, people[0]); err != nil {
			t.Error(err)
		}
		if _, err := store.UnlinkGroup(t.Context(), channelID, group); err != nil {
			t.Error(err)
		}
	})
	if _, err := h.links.Link(owner, c.ID, group, false); err != nil {
		t.Fatal(err)
	}
	if got := h.members(owner, c.ID); !slices.Contains(got, people[0]) {
		t.Errorf("members %v, want %s back through the link", got, people[0])
	}
}

// Following one person joins and leaves channels in one transaction, so
// it holds them in the order of their ids whichever it does in them: two
// that hold the same channels cannot wait for each other.
func TestAFollowHoldsItsChannelsInOneOrder(t *testing.T) {
	h := newHarness(t)
	owner, _ := h.Member()
	group, people := h.crowd(1)
	var ids []uuid.UUID
	for _, name := range []string{"a", "b", "c", "d"} {
		ids = append(ids, h.Channel(owner, name, chat.KindPublic).ID)
	}
	slices.SortFunc(ids, uuid.UUID.Compare)
	// Out of the first and the third the link is gone, in the others it is
	// new: what an earlier version left to do and a link made since.
	for _, i := range []int{0, 2} {
		if _, err := h.links.Link(owner, ids[i], group, false); err != nil {
			t.Fatal(err)
		}
		if _, err := h.Store.UnlinkGroup(t.Context(), ids[i], group); err != nil {
			t.Fatal(err)
		}
	}
	h.groups[group] = nil
	for _, i := range []int{1, 3} {
		if _, err := h.links.Link(owner, ids[i], group, false); err != nil {
			t.Fatal(err)
		}
	}
	var held []uuid.UUID
	h.Store.OnLock(func(_ chat.Store, channelID uuid.UUID) { held = append(held, channelID) })
	if err := h.links.Follow(context.Background(), group, people[0], true, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if held = slices.Compact(held); !slices.Equal(held, ids) {
		t.Errorf("held %v, want each once in the order %v", held, ids)
	}
	h.Store.OnLock(nil)
	for i, id := range ids {
		if in := slices.Contains(h.members(owner, id), people[0]); in != (i%2 == 1) {
			t.Errorf("channel %d: a member %v", i, in)
		}
	}
}
