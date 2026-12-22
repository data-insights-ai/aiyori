// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package grouplinks_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/grouplinks"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// unlinked links a group of n people to a private channel and unlinks it;
// it returns the group, who is in the channel after it, and how often the
// unlink took the channel's lock.
func (h *harness) unlinked(t *testing.T, n int) (people, stayed []uuid.UUID, locks int) {
	t.Helper()
	owner, ownerID := h.Member()
	group, people := h.crowd(n)
	h.by.Creators[group] = ownerID
	c := h.Channel(owner, "ops-"+group.String(), chat.KindPrivate)
	if _, err := h.links.Link(owner, c.ID, group, false); err != nil {
		t.Fatal(err)
	}
	for _, id := range h.by.Later {
		if err := h.links.Follow(t.Context(), group, id, true, h.Now); err != nil {
			t.Fatal(err)
		}
	}
	h.by.Later = nil
	h.Store.Events()
	h.Store.Notices()
	h.Store.OnLock(func(chat.Store, uuid.UUID) { locks++ })
	if err := h.links.Unlink(owner, c.ID, group); err != nil {
		t.Fatal(err)
	}
	h.Store.OnLock(nil)
	if _, err := h.Service.Members(h.as(people[0]), c.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("one who left reads the channel: %v", err)
	}
	return people, h.members(owner, c.ID), locks
}

// Everyone a large group brought leaves with its link, before the unlink
// answers, and is told, recorded and audited as one alone is; how often
// the channel is held does not grow with them.
func TestALargeGroupLeavesWithItsLink(t *testing.T) {
	h := newHarness(t)
	_, _, alone := h.unlinked(t, 1)
	before := h.audited(audit.MemberRemoved, "group")
	people, stayed, locks := h.unlinked(t, 2*channels.AtOnce+5)
	if len(stayed) != 1 || locks != alone {
		t.Errorf("%d members with the owner, %d locks, want the owner alone and %d as for one person", len(stayed), locks, alone)
	}
	removed, told := map[uuid.UUID]int{}, map[string]int{}
	for _, e := range h.Store.Events() {
		switch e.Type {
		case chat.MemberRemoved:
			removed[e.UserID]++
		case chat.ChannelsChanged:
			told[e.Topic]++
		}
	}
	gone, notices := map[uuid.UUID]int{}, map[uuid.UUID]int{}
	for _, m := range h.Store.Notices() {
		switch m := m.(type) {
		case notify.Gone:
			gone[m.UserID]++
		case notify.Request:
			for _, to := range m.Recipients {
				if to.Source == grouplinks.SourceLeft {
					notices[to.UserID]++
				}
			}
		}
	}
	for _, id := range people {
		if removed[id] != 1 || told[chat.UserTopic(id)] != 1 || gone[id] != 1 || notices[id] != 1 {
			t.Errorf("%s: %d member.removed, %d on their own topic, %d ended and %d new notifications, want one each",
				id, removed[id], told[chat.UserTopic(id)], gone[id], notices[id])
		}
	}
	if n := h.audited(audit.MemberRemoved, "group") - before; n != len(people) {
		t.Errorf("%d audited, want %d", n, len(people))
	}
}

// A link that goes because its maker manages the group no more, and one
// of a deleted group, take everyone out at once too.
func TestALargeGroupLeavesWithTheRightAndWithTheGroup(t *testing.T) {
	for name, end := range map[string]func(h *harness, group uuid.UUID) error{
		"the right went":    func(h *harness, g uuid.UUID) error { return h.links.Recheck(h.T.Context(), g, uuid.UUID{}) },
		"the group is gone": func(h *harness, g uuid.UUID) error { return h.links.Forget(h.T.Context(), g) },
	} {
		h := newHarness(t)
		owner, ownerID := h.Member()
		group, _ := h.crowd(channels.AtOnce + 5)
		h.by.Creators[group] = ownerID
		c := h.Channel(owner, "ops", chat.KindPrivate)
		if _, err := h.links.Link(owner, c.ID, group, false); err != nil {
			t.Fatal(err)
		}
		for _, id := range h.by.Later {
			if err := h.links.Follow(t.Context(), group, id, true, h.Now); err != nil {
				t.Fatal(err)
			}
		}
		if n := len(h.members(owner, c.ID)); n != channels.AtOnce+6 {
			t.Fatalf("%s: %d members with the link", name, n)
		}
		if err := end(h, group); err != nil {
			t.Fatal(err)
		}
		if n := len(h.members(owner, c.ID)); n != 1 {
			t.Errorf("%s: %d members, want the owner alone", name, n)
		}
	}
}
