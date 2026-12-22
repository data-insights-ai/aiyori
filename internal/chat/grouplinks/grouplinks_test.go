// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package grouplinks_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/grouplinks"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

type harness struct {
	*chattest.Stack
	links  *grouplinks.Service
	groups chattest.Groups
	// by is groups with their creators and the hook of a hold.
	by *chattest.GroupsBy
}

func newHarness(t *testing.T) *harness {
	h := &harness{Stack: chattest.NewStack(t), groups: chattest.Groups{}}
	h.by = &chattest.GroupsBy{Groups: h.groups, Creators: map[uuid.UUID]uuid.UUID{}}
	h.Service.SetGroups(h.by)
	h.links = grouplinks.New(h.Service, h.Store)
	return h
}

// as is the context of the member id.
func (h *harness) as(id uuid.UUID) context.Context {
	return identity.WithPrincipal(h.T.Context(), identity.Principal{UserID: id, Role: identity.RoleMember})
}

func (h *harness) members(ctx context.Context, channelID uuid.UUID) []uuid.UUID {
	h.T.Helper()
	ms, err := h.Service.Members(ctx, channelID)
	if err != nil {
		h.T.Fatal(err)
	}
	var out []uuid.UUID
	for _, m := range ms {
		out = append(out, m.UserID)
	}
	return out
}

// sources are the notices' sources for the person, in order.
func (h *harness) sources(userID uuid.UUID) []notify.Source {
	var out []notify.Source
	for _, m := range h.Store.Notices() {
		r, ok := m.(notify.Request)
		if !ok {
			continue
		}
		for _, to := range r.Recipients {
			if to.UserID == userID {
				out = append(out, to.Source)
			}
		}
	}
	return out
}

func (h *harness) audited(action audit.Action, reason string) int {
	n := 0
	for _, e := range h.Audit.Entries() {
		if e.Action == action && e.Details["reason"] == reason {
			n++
		}
	}
	return n
}

func TestALinkedGroupsMembersJoinAndLeaveTheChannel(t *testing.T) {
	h := newHarness(t)
	owner, ownerID := h.Member()
	_, adaID := h.Member()
	_, bobID := h.Member()
	_, guestID := h.Person(identity.RoleGuest)
	backend := uuid.NewV7()
	h.groups[backend] = []uuid.UUID{adaID, guestID}
	h.by.Creators[backend] = ownerID
	c := h.Channel(owner, "backend", chat.KindPrivate)
	if _, err := h.Channels.AddMember(owner, c.ID, bobID); err != nil {
		t.Fatal(err)
	}

	if _, err := h.links.Link(owner, c.ID, backend, false); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(h.Store.Events(), func(e chat.Event) bool {
		return e.Type == chat.GroupLinksChanged && e.Topic == chat.ChannelTopic(c.ID)
	}) {
		t.Errorf("the channel's members hear nothing of the link: %+v", h.Store.Events())
	}
	if got := h.members(owner, c.ID); !slices.Contains(got, adaID) || slices.Contains(got, guestID) {
		t.Fatalf("members %v: Ada joins through the group, the guest never", got)
	}
	if got := h.sources(adaID); !slices.Equal(got, []notify.Source{grouplinks.SourceJoined}) {
		t.Errorf("Ada's notices %v", got)
	}

	// Bob joins the group, later leaves it: he came by hand and stays.
	if err := h.links.Follow(context.Background(), backend, bobID, true, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if err := h.links.Follow(context.Background(), backend, bobID, false, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got := h.members(owner, c.ID); !slices.Contains(got, bobID) {
		t.Errorf("members %v: Bob was added by hand and stays", got)
	}
	// A guest who is somehow in the group is never added, whatever path.
	if err := h.links.Follow(context.Background(), backend, guestID, true, time.Time{}); err != nil {
		t.Fatal(err)
	}
	// Ada leaves the group: she came only through it and leaves; hearing
	// it twice changes nothing.
	for range 2 {
		if err := h.links.Follow(context.Background(), backend, adaID, false, time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
	got := h.members(owner, c.ID)
	if slices.Contains(got, adaID) || slices.Contains(got, guestID) || !slices.Contains(got, ownerID) {
		t.Errorf("members %v", got)
	}
	if got := h.sources(adaID); !slices.Equal(got, []notify.Source{grouplinks.SourceLeft}) {
		t.Errorf("Ada's notices %v: one, however often heard", got)
	}
	if h.audited(audit.MemberAdded, "group") != 1 || h.audited(audit.MemberRemoved, "group") != 1 {
		t.Errorf("audit %+v", h.Audit.Entries())
	}
}

func TestTwoGroupsKeepAMemberUntilTheLastLeaves(t *testing.T) {
	h := newHarness(t)
	owner, _ := h.Member()
	_, adaID := h.Member()
	a, b := uuid.NewV7(), uuid.NewV7()
	h.groups[a], h.groups[b] = []uuid.UUID{adaID}, []uuid.UUID{adaID}
	c := h.Channel(owner, "ops", chat.KindPublic)
	for _, g := range []uuid.UUID{a, b} {
		if _, err := h.links.Link(owner, c.ID, g, false); err != nil {
			t.Fatal(err)
		}
	}
	through, err := h.links.Through(owner, c.ID)
	if err != nil || len(through[adaID]) != 2 {
		t.Fatalf("through %v, %v", through, err)
	}
	if err := h.links.Unlink(owner, c.ID, a); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(h.members(owner, c.ID), adaID) {
		t.Error("Ada still comes through the other group")
	}
	if err := h.links.Forget(context.Background(), b); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(h.members(owner, c.ID), adaID) {
		t.Error("the deleted group took the last way in")
	}
	if links, err := h.links.Links(owner, c.ID); err != nil || len(links) != 0 {
		t.Errorf("links %v, %v", links, err)
	}
}

func TestOnlyAnAdminSetsADefaultLink(t *testing.T) {
	h := newHarness(t)
	owner, _ := h.Member()
	admin, _ := h.Person(identity.RoleAdmin)
	outsider, _ := h.Member()
	g := uuid.NewV7()
	h.groups[g] = nil
	c := h.Channel(owner, "all", chat.KindPublic)
	if _, err := h.links.Link(owner, c.ID, g, true); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("an owner's default link: %v", err)
	}
	if _, err := h.links.Link(outsider, c.ID, g, false); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a non-owner's link: %v", err)
	}
	if _, err := h.links.Link(owner, c.ID, uuid.NewV7(), false); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("an unknown group: %v", err)
	}
	l, err := h.links.Link(admin, c.ID, g, true)
	if err != nil || !l.Default {
		t.Fatalf("%+v, %v", l, err)
	}
	if err := h.links.Unlink(owner, c.ID, g); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("an owner removes a default link: %v", err)
	}
	if _, err := h.links.Link(owner, c.ID, g, false); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("an owner demotes a default link: %v", err)
	}
	if err := h.links.Unlink(admin, c.ID, g); err != nil {
		t.Error(err)
	}
}

// One who came through a group and is then added by hand is in by hand:
// they stay when the group lets them go.
func TestAnAddByHandMakesAGroupMemberStay(t *testing.T) {
	h := newHarness(t)
	owner, ownerID := h.Member()
	_, adaID := h.Member()
	ops := uuid.NewV7()
	h.groups[ops] = []uuid.UUID{adaID}
	h.by.Creators[ops] = ownerID
	c := h.Channel(owner, "ops", chat.KindPrivate)
	if _, err := h.links.Link(owner, c.ID, ops, false); err != nil {
		t.Fatal(err)
	}
	h.Store.Events()
	if _, err := h.Channels.AddMember(owner, c.ID, adaID); err != nil {
		t.Fatal(err)
	}
	if got := chattest.Topics(h.Store.Events()); !slices.Equal(got, []string{"group_links.changed " + chat.ChannelTopic(c.ID)}) {
		t.Errorf("events %v: only how she is in changed", got)
	}
	if through, err := h.links.Through(owner, c.ID); err != nil || len(through[adaID]) != 0 {
		t.Fatalf("through %v, %v: Ada is in by hand now", through, err)
	}
	if err := h.links.Follow(context.Background(), ops, adaID, false, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if err := h.links.Unlink(owner, c.ID, ops); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(h.members(owner, c.ID), adaID) {
		t.Error("Ada, added by hand, left with the group")
	}
}

// A removal by hand removes whatever the way in, and a membership from
// before it brings nobody back: a late or repeated event does not. One
// who joins the group again afterwards, or a new link, does.
func TestARemovalByHandHoldsAgainstOlderGroupEvents(t *testing.T) {
	h := newHarness(t)
	owner, _ := h.Member()
	ada, adaID := h.Member()
	ops := uuid.NewV7()
	h.groups[ops] = []uuid.UUID{adaID}
	c := h.Channel(owner, "ops", chat.KindPublic)
	joined := h.Now.Add(-time.Hour)
	if _, err := h.links.Link(owner, c.ID, ops, false); err != nil {
		t.Fatal(err)
	}
	if err := h.Channels.RemoveMember(owner, c.ID, adaID); err != nil {
		t.Fatal(err)
	}
	if err := h.links.Follow(context.Background(), ops, adaID, true, joined); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(h.members(owner, c.ID), adaID) {
		t.Fatal("an event of the old membership brought Ada back")
	}
	h.Now = h.Now.Add(time.Minute) // she leaves the group and joins it again
	if err := h.links.Follow(context.Background(), ops, adaID, true, h.Now); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(h.members(owner, c.ID), adaID) {
		t.Fatal("joining the group again brings Ada in")
	}
	// Leaving by herself is a removal by hand too; a new link brings her in.
	if err := h.Channels.RemoveMember(ada, c.ID, adaID); err != nil {
		t.Fatal(err)
	}
	if err := h.links.Unlink(owner, c.ID, ops); err != nil {
		t.Fatal(err)
	}
	if _, err := h.links.Link(owner, c.ID, ops, false); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(h.members(owner, c.ID), adaID) {
		t.Error("a new link brings Ada in")
	}
}

// A link while a member joins and another leaves the group: their changes
// commit as the hold begins, so the hold reads them; the one who joined
// comes in and the one who left stays out. A change after waits for the
// hold, and its event finds the link.
func TestALinkMissesNoChangeMadeMeanwhile(t *testing.T) {
	h := newHarness(t)
	owner, _ := h.Member()
	_, adaID := h.Member()
	_, bobID := h.Member()
	ops := uuid.NewV7()
	h.groups[ops] = []uuid.UUID{adaID}
	c := h.Channel(owner, "ops", chat.KindPublic)
	h.by.BeforeLock = func() {
		h.by.BeforeLock = nil
		h.groups[ops] = []uuid.UUID{bobID} // Bob joins, Ada leaves, both heard now
		for _, e := range []struct {
			who uuid.UUID
			in  bool
		}{{bobID, true}, {adaID, false}} {
			if err := h.links.Follow(context.Background(), ops, e.who, e.in, h.Now); err != nil {
				t.Error(err)
			}
		}
	}
	if _, err := h.links.Link(owner, c.ID, ops, false); err != nil {
		t.Fatal(err)
	}
	got := h.members(owner, c.ID)
	if !slices.Contains(got, bobID) || slices.Contains(got, adaID) {
		t.Errorf("members %v: Bob, who joined meanwhile, in; Ada, who left, out", got)
	}
}

// An owner links any group to a public channel; to a private one only a
// group they manage, and an admin any.
func TestAPrivateChannelLinksOnlyAGroupItsOwnerManages(t *testing.T) {
	h := newHarness(t)
	owner, ownerID := h.Member()
	admin, adminID := h.Person(identity.RoleAdmin)
	theirs, mine := uuid.NewV7(), uuid.NewV7()
	h.groups[theirs], h.groups[mine] = nil, nil
	h.by.Creators[mine] = ownerID
	private := h.Channel(owner, "private", chat.KindPrivate)
	public := h.Channel(owner, "public", chat.KindPublic)
	if _, err := h.links.Link(owner, private.ID, theirs, false); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("an owner links a group they do not manage to a private channel: %v", err)
	}
	if _, err := h.links.Link(owner, private.ID, mine, false); err != nil {
		t.Errorf("their own group: %v", err)
	}
	if _, err := h.links.Link(owner, public.ID, theirs, false); err != nil {
		t.Errorf("any group to a public channel: %v", err)
	}
	if _, err := h.Channels.AddMember(owner, private.ID, adminID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.links.Link(admin, private.ID, theirs, false); err != nil {
		t.Errorf("an admin: %v", err)
	}
}

// An unlink, and a deleted group's links, that stop midway finish on a
// retry: the link goes last, so the leaves left over are still found.
func TestAnUnlinkStoppedMidwayFinishesOnARetry(t *testing.T) {
	for _, forget := range []bool{false, true} {
		h := newHarness(t)
		owner, _ := h.Member()
		_, adaID := h.Member()
		_, bobID := h.Member()
		ops := uuid.NewV7()
		h.groups[ops] = []uuid.UUID{adaID, bobID}
		c := h.Channel(owner, "ops", chat.KindPublic)
		if _, err := h.links.Link(owner, c.ID, ops, false); err != nil {
			t.Fatal(err)
		}
		crash := errors.New("crash")
		h.Store.FailDeleteMember(func(_, userID uuid.UUID) error {
			if userID == bobID {
				return crash
			}
			return nil
		})
		undo := func() error {
			if forget {
				return h.links.Forget(context.Background(), ops)
			}
			return h.links.Unlink(owner, c.ID, ops)
		}
		if err := undo(); !errors.Is(err, crash) {
			t.Fatalf("forget %v: %v", forget, err)
		}
		if links, _ := h.links.Links(owner, c.ID); len(links) != 1 {
			t.Fatalf("forget %v: the link went before the leaves: %v", forget, links)
		}
		h.Store.FailDeleteMember(nil)
		if err := undo(); err != nil {
			t.Fatal(err)
		}
		got := h.members(owner, c.ID)
		links, _ := h.links.Links(owner, c.ID)
		if slices.Contains(got, adaID) || slices.Contains(got, bobID) || len(links) != 0 {
			t.Errorf("forget %v: members %v, links %v after the retry", forget, got, links)
		}
	}
}

// twoLinks is a public channel of an owner with two linked groups: one
// they manage (mine) and one they do not (theirs).
type twoLinks struct {
	h            *harness
	owner        context.Context
	channel      uuid.UUID
	theirs, mine uuid.UUID
}

func newTwoLinks(t *testing.T) twoLinks {
	h := newHarness(t)
	owner, ownerID := h.Member()
	w := twoLinks{h: h, owner: owner, theirs: uuid.NewV7(), mine: uuid.NewV7()}
	h.groups[w.theirs], h.groups[w.mine] = nil, nil
	h.by.Creators[w.mine] = ownerID
	w.channel = h.Channel(owner, "ops", chat.KindPublic).ID
	for _, g := range []uuid.UUID{w.theirs, w.mine} {
		if _, err := h.links.Link(owner, w.channel, g, false); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

func (w twoLinks) makePrivate(as context.Context) error {
	private := chat.KindPrivate
	_, err := w.h.Channels.UpdateChannel(as, w.channel, channels.ChannelChange{Kind: &private})
	return err
}

// A public channel's owner links any group; making it private then is
// refused while a linked group is one they could not link to a private
// channel, naming it, until they unlink it.
func TestMakingAChannelPrivateKeepsOnlyLinksItsOwnerMayHave(t *testing.T) {
	w := newTwoLinks(t)
	err := w.makePrivate(w.owner)
	var linked *channels.LinkedGroupsError
	if !errors.As(err, &linked) || !errors.Is(err, chat.ErrConflict) || !slices.Equal(linked.GroupIDs, []uuid.UUID{w.theirs}) {
		t.Fatalf("the owner makes it private with a group they do not manage: %v", err)
	}
	if err := w.h.links.Unlink(w.owner, w.channel, w.theirs); err != nil {
		t.Fatal(err)
	}
	if err := w.makePrivate(w.owner); err != nil {
		t.Errorf("with their own group left: %v", err)
	}
}

// An admin's change to private keeps the links.
func TestAnAdminMakesAChannelPrivateWithItsLinks(t *testing.T) {
	w := newTwoLinks(t)
	admin, adminID := w.h.Person(identity.RoleAdmin)
	if _, err := w.h.Channels.AddMember(w.owner, w.channel, adminID); err != nil {
		t.Fatal(err)
	}
	if err := w.makePrivate(admin); err != nil {
		t.Fatalf("an admin makes it private: %v", err)
	}
	if links, _ := w.h.links.Links(w.owner, w.channel); len(links) != 2 {
		t.Errorf("links %v: an admin's change keeps them", links)
	}
}

// A group linked while the change to private reads the links, before it
// holds them: the change reads them again under the hold and refuses the
// group the owner does not manage.
func TestMakingAChannelPrivateSeesALinkMadeMeanwhile(t *testing.T) {
	w := newTwoLinks(t)
	if err := w.h.links.Unlink(w.owner, w.channel, w.theirs); err != nil {
		t.Fatal(err)
	}
	w.h.by.BeforeLock = func() {
		w.h.by.BeforeLock = nil
		if _, err := w.h.links.Link(w.owner, w.channel, w.theirs, false); err != nil {
			t.Error(err)
		}
	}
	var linked *channels.LinkedGroupsError
	if err := w.makePrivate(w.owner); !errors.As(err, &linked) || !slices.Equal(linked.GroupIDs, []uuid.UUID{w.theirs}) {
		t.Errorf("made private with a group linked meanwhile: %v", err)
	}
}

// An end-to-end encrypted channel links no group, and one that became
// encrypted with a link takes nobody through it: its owners choose its
// members, not a group's manager nor a Google Workspace admin.
func TestAnEncryptedChannelTakesNobodyThroughAGroup(t *testing.T) {
	h := newHarness(t)
	owner, ownerID := h.Member()
	_, adaID := h.Member()
	backend := uuid.NewV7()
	h.groups[backend] = []uuid.UUID{adaID}
	h.by.Creators[backend] = ownerID
	sealed := h.Channel(owner, "sealed", chat.KindPrivate)
	h.Store.SetEncrypted(sealed.ID)
	if _, err := h.links.Link(owner, sealed.ID, backend, false); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("a link of an encrypted channel: %v", err)
	}
	linked := h.Channel(owner, "linked", chat.KindPrivate)
	if _, err := h.links.Link(owner, linked.ID, backend, false); err != nil {
		t.Fatal(err)
	}
	if err := h.links.Follow(context.Background(), backend, adaID, false, time.Time{}); err != nil {
		t.Fatal(err)
	}
	h.Store.SetEncrypted(linked.ID)
	if err := h.links.Follow(context.Background(), backend, adaID, true, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got := h.members(owner, linked.ID); slices.Contains(got, adaID) {
		t.Errorf("members %v: joined an encrypted channel through the group", got)
	}
}
