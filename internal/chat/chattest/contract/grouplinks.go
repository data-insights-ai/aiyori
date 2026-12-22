// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/grouplinks"
)

// grouplinksCases are what a grouplinks.Store holds of the groups linked
// to channels and the members who came through them (docs/explanation/user-groups.md).
var grouplinksCases = cases{
	{"a link is stored once, changed, listed three ways and removed", links},
	{"members come through groups and are taken out by hand", membersThroughGroups},
}

func link(t *testing.T, s Store, channelID, groupID, by uuid.UUID, as grouplinks.Right, minute int) grouplinks.Link {
	t.Helper()
	l := grouplinks.Link{ChannelID: channelID, GroupID: groupID, LinkedBy: by, LinkedAs: as, LinkedAt: at(minute)}
	if added := must(s.LinkGroup(t.Context(), l))(t); !added {
		t.Fatalf("link %+v is not new", l)
	}
	return l
}

func links(t *testing.T, s Store) {
	ctx, ada, manager := t.Context(), uuid.NewV7(), uuid.NewV7()
	c, other := channel(t, s, chat.KindPrivate, "team", ada, 1), channel(t, s, chat.KindPrivate, "other", ada, 1)
	devs, ops := uuid.NewV7(), uuid.NewV7()
	first := link(t, s, c.ID, devs, ada, grouplinks.RightOwner, 2)
	link(t, s, c.ID, ops, manager, grouplinks.RightManager, 3)
	link(t, s, other.ID, devs, manager, grouplinks.RightManager, 4)
	first.Default = true
	if added := must(s.LinkGroup(ctx, first))(t); added {
		t.Error("a link changed is new")
	}
	got := must(s.GroupLink(ctx, c.ID, devs))(t)
	if !got.Default || got.LinkedBy != ada || got.LinkedAs != grouplinks.RightOwner || !got.LinkedAt.Equal(at(2)) {
		t.Errorf("the link: %+v", got)
	}
	if _, err := s.GroupLink(ctx, other.ID, ops); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("no link: %v", err)
	}
	if got := linkGroups(must(s.GroupLinksOfChannel(ctx, c.ID))(t)); !slices.Equal(got, []uuid.UUID{devs, ops}) {
		t.Errorf("the channel's links, oldest first: %v", got)
	}
	if got := linkChannels(must(s.GroupLinksOfGroup(ctx, devs))(t)); !slices.Equal(got, sorted(c.ID, other.ID)) {
		t.Errorf("the group's links, by channel: %v", got)
	}
	if got := linkChannels(must(s.GroupLinksByLinker(ctx, manager))(t)); !slices.Equal(got, sorted(c.ID, other.ID)) {
		t.Errorf("the manager's links: %v", got)
	}
	if got := must(s.LinkedGroupIDs(ctx, c.ID))(t); !slices.Equal(got, sorted(devs, ops)) {
		t.Errorf("linked group ids: %v", got)
	}
	if err := s.HoldLinksAsManager(ctx, c.ID, manager); err != nil {
		t.Fatal(err)
	}
	if got := must(s.GroupLink(ctx, c.ID, devs))(t); got.LinkedBy != manager || got.LinkedAs != grouplinks.RightManager {
		t.Errorf("the owner's link held by the manager: %+v", got)
	}
	if removed := must(s.UnlinkGroup(ctx, c.ID, ops))(t); !removed {
		t.Error("unlinked")
	}
	if removed := must(s.UnlinkGroup(ctx, c.ID, ops))(t); removed {
		t.Error("unlinked again")
	}
}

func membersThroughGroups(t *testing.T, s Store) {
	ctx, ada, bob, eve := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	c := channel(t, s, chat.KindPrivate, "team", ada, 1)
	devs, ops := uuid.NewV7(), uuid.NewV7()
	link(t, s, c.ID, devs, ada, grouplinks.RightOwner, 2)
	link(t, s, c.ID, ops, ada, grouplinks.RightOwner, 2)
	join(t, s, c.ID, bob, chat.RoleMember, 3)
	join(t, s, c.ID, eve, chat.RoleMember, 3)
	for _, g := range []uuid.UUID{devs, ops} {
		if err := s.AddMemberGroup(ctx, c.ID, bob, g); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AddMemberGroup(ctx, c.ID, eve, devs); err != nil {
		t.Fatal(err)
	}
	if got := must(s.MemberGroups(ctx, c.ID, bob))(t); !sameSet(got, []uuid.UUID{devs, ops}) {
		t.Errorf("bob's groups: %v", got)
	}
	if got := must(s.MemberGroups(ctx, c.ID, ada))(t); len(got) != 0 {
		t.Errorf("ada came by hand: %v", got)
	}
	if got := must(s.MembersThroughGroup(ctx, c.ID, devs))(t); !sameSet(got, []uuid.UUID{bob, eve}) {
		t.Errorf("through devs: %v", got)
	}
	if got := must(s.ChannelsThroughGroup(ctx, devs, bob))(t); !sameSet(got, []uuid.UUID{c.ID}) {
		t.Errorf("bob came through devs to %v", got)
	}
	if got := must(s.ChannelsThroughGroup(ctx, devs, ada))(t); len(got) != 0 {
		t.Errorf("ada came through devs to %v", got)
	}
	if got := must(s.MemberGroupsOfChannel(ctx, c.ID))(t); len(got) != 2 || !sameSet(got[bob], []uuid.UUID{devs, ops}) || !sameSet(got[eve], []uuid.UUID{devs}) {
		t.Errorf("the channel's member groups: %v", got)
	}
	membersByHand(t, s, c.ID, ada, bob, eve, ops)
}

// membersByHand is membersThroughGroups on: bob leaves one group, and eve
// is taken out and added by hand.
func membersByHand(t *testing.T, s Store, channelID, ada, bob, eve, ops uuid.UUID) {
	ctx := t.Context()
	if dropped := must(s.DropMemberGroup(ctx, channelID, bob, ops))(t); !dropped {
		t.Error("dropped")
	}
	if dropped := must(s.DropMemberGroup(ctx, channelID, bob, ops))(t); dropped {
		t.Error("dropped again")
	}
	if _, removed, err := s.RemovedByHand(ctx, channelID, eve); err != nil || removed {
		t.Errorf("eve was not taken out: %v, %v", removed, err)
	}
	if err := s.MarkRemovedByHand(ctx, channelID, eve, at(5)); err != nil {
		t.Fatal(err)
	}
	if when, removed, err := s.RemovedByHand(ctx, channelID, eve); err != nil || !removed || !when.Equal(at(5)) {
		t.Errorf("eve taken out by hand: %v, %v, %v", when, removed, err)
	}
	if err := s.ForgetHandRemovals(ctx, channelID, []uuid.UUID{ada, eve}); err != nil {
		t.Fatal(err)
	}
	if _, removed, err := s.RemovedByHand(ctx, channelID, eve); err != nil || removed {
		t.Errorf("eve's removal, forgotten: %v, %v", removed, err)
	}
	if err := s.MarkRemovedByHand(ctx, channelID, eve, at(5)); err != nil {
		t.Fatal(err)
	}
	if through := must(s.MarkAddedByHand(ctx, channelID, eve))(t); !through {
		t.Error("eve came through a group before she was added by hand")
	}
	if through := must(s.MarkAddedByHand(ctx, channelID, eve))(t); through {
		t.Error("eve is in by hand already")
	}
	if _, removed, err := s.RemovedByHand(ctx, channelID, eve); err != nil || removed {
		t.Errorf("eve added by hand since: %v, %v", removed, err)
	}
	if got := must(s.MemberGroups(ctx, channelID, eve))(t); len(got) != 0 {
		t.Errorf("added by hand forgets the groups: %v", got)
	}
}

func linkGroups(ls []grouplinks.Link) []uuid.UUID {
	out := make([]uuid.UUID, len(ls))
	for i, l := range ls {
		out[i] = l.GroupID
	}
	return out
}

func linkChannels(ls []grouplinks.Link) []uuid.UUID {
	out := make([]uuid.UUID, len(ls))
	for i, l := range ls {
		out[i] = l.ChannelID
	}
	return out
}
