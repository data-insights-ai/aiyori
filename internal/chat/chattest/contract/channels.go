// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
)

// channelsCases are what a channels.Store holds of channels and their members.
var channelsCases = cases{
	{"a channel is stored once by name and direct key, and changed", storedChannels},
	{"members join once, leave, hide and are counted", members},
	{"a member's list keeps the reach and what another reads", channelsOfUser},
	{"default, direct, readable and shared channels", channelLists},
	{"the directory lists by kind, membership and text", directory},
	{"posters are listed in order and forgotten", posters},
}

func storedChannels(t *testing.T, s Store) {
	ctx, ada := t.Context(), uuid.NewV7()
	general := channel(t, s, chat.KindPublic, "general", ada, 1)
	if general.Name != "general" || general.Kind != chat.KindPublic || general.CreatedBy != ada || !general.CreatedAt.Equal(at(1)) || general.Archived() {
		t.Errorf("stored: %+v", general)
	}
	err := s.InsertChannel(ctx, chat.Channel{ID: uuid.NewV7(), Kind: chat.KindPrivate, Name: "general", CreatedBy: ada, CreatedAt: at(2)})
	if !errors.Is(err, chat.ErrConflict) {
		t.Errorf("a taken name: %v", err)
	}
	direct := channel(t, s, chat.KindDirect, "ada:bob", ada, 2)
	err = s.InsertChannel(ctx, chat.Channel{ID: uuid.NewV7(), Kind: chat.KindDirect, DirectKey: "ada:bob", CreatedBy: ada, CreatedAt: at(3)})
	if !errors.Is(err, chat.ErrConflict) {
		t.Errorf("a taken direct key: %v", err)
	}
	if got, err := s.ChannelByDirectKey(ctx, "ada:bob"); err != nil || got.ID != direct.ID {
		t.Errorf("by direct key: %+v, %v", got, err)
	}
	if _, err := s.ChannelByDirectKey(ctx, "ada:eve"); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("an unknown direct key: %v", err)
	}
	if _, err := s.ChannelByID(ctx, uuid.NewV7()); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("an unknown channel: %v", err)
	}
	archived := at(4)
	general.Name, general.Topic, general.Description, general.Default, general.ArchivedAt = "all", "All of us", "Everyone", true, &archived
	if err := s.UpdateChannel(ctx, general); err != nil {
		t.Fatal(err)
	}
	got, err := s.ChannelByID(ctx, general.ID)
	if err != nil || got.Name != "all" || got.Topic != "All of us" || got.Description != "Everyone" ||
		!got.Default || got.ArchivedAt == nil || !got.ArchivedAt.Equal(archived) {
		t.Errorf("changed: %+v, %v", got, err)
	}
	other := channel(t, s, chat.KindPublic, "other", ada, 5)
	other.Name = "all"
	if err := s.UpdateChannel(ctx, other); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("a rename to a taken name: %v", err)
	}
	err = s.InTx(ctx, func(ctx2 context.Context, tx chat.Store) error {
		if c, err := tx.ChannelForUpdate(ctx2, general.ID); err != nil || c.Name != "all" {
			t.Errorf("for update: %+v, %v", c, err)
		}
		if c, err := tx.ChannelForKeyShare(ctx2, other.ID); err != nil || c.Name != "other" {
			t.Errorf("for key share: %+v, %v", c, err)
		}
		_, err := tx.ChannelForUpdate(ctx2, uuid.NewV7())
		return err
	})
	if !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("an unknown channel for update: %v", err)
	}
}

func members(t *testing.T, s Store) {
	ctx, ada, bob, eve := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	c := channel(t, s, chat.KindPrivate, "team", ada, 1)
	join(t, s, c.ID, bob, chat.RoleMember, 2)
	if err := s.InsertMember(ctx, chat.Member{ChannelID: c.ID, UserID: bob, Role: chat.RoleOwner, JoinedAt: at(3)}); err != nil {
		t.Errorf("joining again: %v", err)
	}
	if m, err := s.Member(ctx, c.ID, bob); err != nil || m.Role != chat.RoleMember || !m.JoinedAt.Equal(at(2)) || m.HiddenAt != nil {
		t.Errorf("an existing member stays as is: %+v, %v", m, err)
	}
	if added, err := s.InsertNewMember(ctx, chat.Member{ChannelID: c.ID, UserID: bob, Role: chat.RoleMember, JoinedAt: at(3)}); err != nil || added {
		t.Errorf("a new member who was one: %v, %v", added, err)
	}
	if added, err := s.InsertNewMember(ctx, chat.Member{ChannelID: c.ID, UserID: eve, Role: chat.RoleMember, JoinedAt: at(3)}); err != nil || !added {
		t.Errorf("a new member: %v, %v", added, err)
	}
	if _, err := s.Member(ctx, c.ID, uuid.NewV7()); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("no member: %v", err)
	}
	all, err := s.MembersOfChannel(ctx, c.ID)
	if got := memberIDs(all); err != nil || !sameSet(got, []uuid.UUID{ada, bob, eve}) {
		t.Errorf("members: %v, %v", got, err)
	}
	if among, err := s.MembersAmong(ctx, c.ID, []uuid.UUID{bob, uuid.NewV7(), eve}); err != nil || !sameSet(among, []uuid.UUID{bob, eve}) {
		t.Errorf("members among: %v, %v", among, err)
	}
	if owners, err := s.OwnersOfChannel(ctx, c.ID); err != nil || !slices.Equal(owners, []uuid.UUID{ada}) {
		t.Errorf("owners: %v, %v", owners, err)
	}
	if n, err := s.CountMembers(ctx, c.ID); err != nil || n != 3 {
		t.Errorf("count: %d, %v", n, err)
	}
	if n, err := s.CountMembersUpTo(ctx, c.ID, 2); err != nil || n != 2 {
		t.Errorf("count up to 2: %d, %v", n, err)
	}
	coMembersAndLeaving(t, s, c.ID, bob, eve)
}

// coMembersAndLeaving goes on with the private channel of ada, bob and eve.
func coMembersAndLeaving(t *testing.T, s Store, channelID, bob, eve uuid.UUID) {
	ctx := t.Context()
	c := chat.Channel{ID: channelID}
	other := channel(t, s, chat.KindPublic, "other", eve, 4)
	join(t, s, other.ID, uuid.NewV7(), chat.RoleMember, 5)
	if co, err := s.CoMembers(ctx, bob); err != nil || len(co) != 3 || !slices.Contains(co, eve) || !slices.Contains(co, bob) {
		t.Errorf("bob's co-members: %v, %v", co, err)
	}
	if co, err := s.CoMembers(ctx, uuid.NewV7()); err != nil || len(co) != 0 {
		t.Errorf("an account in no conversation: %v, %v", co, err)
	}

	if err := s.HideConversation(ctx, c.ID, bob, at(6)); err != nil {
		t.Fatal(err)
	}
	if m, err := s.Member(ctx, c.ID, bob); err != nil || m.HiddenAt == nil || !m.HiddenAt.Equal(at(6)) {
		t.Errorf("hidden: %+v, %v", m, err)
	}
	if shown, err := s.ShowConversation(ctx, c.ID, bob); err != nil || !shown {
		t.Errorf("shown again: %v, %v", shown, err)
	}
	if shown, err := s.ShowConversation(ctx, c.ID, bob); err != nil || shown {
		t.Errorf("shown when it was: %v, %v", shown, err)
	}

	if err := s.DeleteMembers(ctx, c.ID, []uuid.UUID{eve}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteMembers(ctx, c.ID, []uuid.UUID{eve}); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("deleting no member: %v", err)
	}
	if n, err := s.CountMembers(ctx, c.ID); err != nil || n != 2 {
		t.Errorf("count after leaving: %d, %v", n, err)
	}
	if err := s.InTx(ctx, func(ctx context.Context, tx chat.Store) error { return tx.LockMember(ctx, c.ID, eve) }); err != nil {
		t.Errorf("holding no member: %v", err)
	}
}

func channelsOfUser(t *testing.T, s Store) {
	ctx, ada, bob, guest := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	public := channel(t, s, chat.KindPublic, "general", ada, 1)
	private := channel(t, s, chat.KindPrivate, "team", ada, 2)
	direct := channel(t, s, chat.KindDirect, "ada:bob", ada, 3)
	join(t, s, public.ID, bob, chat.RoleMember, 4)
	join(t, s, direct.ID, bob, chat.RoleMember, 4)
	join(t, s, public.ID, guest, chat.RoleMember, 4)

	all := channels.Memberships{User: ada, PublicReads: true, Limit: 10}
	mine, err := s.ChannelsOfUser(ctx, all)
	if want := sorted(public.ID, private.ID, direct.ID); err != nil || !slices.Equal(channelIDs(mine, viewID), want) {
		t.Fatalf("ada's channels: %v, %v; want %v", channelIDs(mine, viewID), err, want)
	}
	if mine[0].Role != chat.RoleOwner {
		t.Errorf("ada's role: %+v", mine[0])
	}
	listed := func(change func(*channels.Memberships)) ([]uuid.UUID, error) {
		l := all
		change(&l)
		views, err := s.ChannelsOfUser(ctx, l)
		return channelIDs(views, viewID), err
	}
	if page, err := listed(func(l *channels.Memberships) { l.After, l.Limit = mine[0].ID, 1 }); err != nil || !slices.Equal(page, []uuid.UUID{mine[1].ID}) {
		t.Errorf("after the first, one: %v, %v", page, err)
	}
	if reached, err := listed(func(l *channels.Memberships) { l.Reach = []uuid.UUID{direct.ID} }); err != nil || !slices.Equal(reached, []uuid.UUID{direct.ID}) {
		t.Errorf("within a reach: %v, %v", reached, err)
	}
	if shared, err := listed(func(l *channels.Memberships) { l.ReadableBy = &bob }); err != nil || !slices.Equal(shared, sorted(public.ID, direct.ID)) {
		t.Errorf("what bob reads too: %v, %v", shared, err)
	}
	nobody := uuid.NewV7()
	if shared, err := listed(func(l *channels.Memberships) { l.ReadableBy = &nobody }); err != nil || !slices.Equal(shared, []uuid.UUID{public.ID}) {
		t.Errorf("what someone in nothing reads too: %v, %v", shared, err)
	}
	asGuest := func(l *channels.Memberships) { l.ReadableBy, l.PublicReads = &nobody, false }
	if shared, err := listed(asGuest); err != nil || len(shared) != 0 {
		t.Errorf("what a guest in nothing reads too: %v, %v", shared, err)
	}
}

func channelLists(t *testing.T, s Store) {
	ctx, ada, bob, eve := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	general := channel(t, s, chat.KindPublic, "general", ada, 1)
	news := channel(t, s, chat.KindPublic, "news", ada, 2)
	team := channel(t, s, chat.KindPrivate, "team", ada, 3)
	direct := channel(t, s, chat.KindDirect, "ada:bob", ada, 4)
	join(t, s, direct.ID, bob, chat.RoleMember, 4)
	join(t, s, team.ID, bob, chat.RoleMember, 4)
	join(t, s, general.ID, bob, chat.RoleMember, 4)
	archived := at(5)
	general.Default, news.Default, news.ArchivedAt = true, true, &archived
	for _, c := range []chat.Channel{general, news} {
		if err := s.UpdateChannel(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	if defaults, err := s.DefaultChannels(ctx); err != nil || !slices.Equal(channelIDs(defaults, chanID), []uuid.UUID{general.ID}) {
		t.Errorf("default channels: %v, %v", channelIDs(defaults, chanID), err)
	}
	for name, want := range map[string]bool{"general": true, "news": true, "ada:bob": false, "sales": false} {
		if taken, err := s.ChannelNameTaken(ctx, name); err != nil || taken != want {
			t.Errorf("the name %s is taken: %v, %v; want %v", name, taken, err, want)
		}
	}
	if directs, err := s.DirectChannelsOf(ctx, bob); err != nil || !slices.Equal(channelIDs(directs, chanID), []uuid.UUID{direct.ID}) {
		t.Errorf("bob's direct conversations: %v, %v", channelIDs(directs, chanID), err)
	}
	readableAndShared(t, s, ada, bob, eve, []uuid.UUID{general.ID, news.ID, team.ID, direct.ID})
}

// readableAndShared goes on with ada's channels general, news (archived),
// team and the direct one with bob, who is in all but news.
func readableAndShared(t *testing.T, s Store, ada, bob, eve uuid.UUID, ids []uuid.UUID) {
	ctx := t.Context()
	general, news, team, direct := chat.Channel{ID: ids[0]}, chat.Channel{ID: ids[1]}, chat.Channel{ID: ids[2]}, chat.Channel{ID: ids[3]}
	asked := append(slices.Clone(ids), uuid.NewV7())
	if readable, err := s.ReadableChannels(ctx, eve, asked, true); err != nil || !sameSet(channelIDs(readable, viewID), []uuid.UUID{general.ID, news.ID}) {
		t.Errorf("what eve reads: %v, %v", channelIDs(readable, viewID), err)
	}
	if readable, err := s.ReadableChannels(ctx, eve, asked, false); err != nil || len(readable) != 0 {
		t.Errorf("what eve reads as a guest: %v, %v", channelIDs(readable, viewID), err)
	}
	readable, err := s.ReadableChannels(ctx, bob, asked, false)
	if err != nil || !sameSet(channelIDs(readable, viewID), []uuid.UUID{general.ID, team.ID, direct.ID}) {
		t.Errorf("what bob reads as a guest: %v, %v", channelIDs(readable, viewID), err)
	}
	for _, v := range readable {
		if v.Role != chat.RoleMember {
			t.Errorf("bob's role in %v: %q", v.ID, v.Role)
		}
	}
	if shared, err := s.SharedChannels(ctx, ada, bob, nil, uuid.UUID{}, 10); err != nil || !slices.Equal(channelIDs(shared, chanID), sorted(general.ID, team.ID)) {
		t.Errorf("shared with bob, no direct one: %v, %v", channelIDs(shared, chanID), err)
	}
	shared, err := s.SharedChannels(ctx, ada, bob, []uuid.UUID{team.ID}, uuid.UUID{}, 10)
	if err != nil || !slices.Equal(channelIDs(shared, chanID), []uuid.UUID{team.ID}) {
		t.Errorf("shared within a reach: %v, %v", channelIDs(shared, chanID), err)
	}
	first := sorted(general.ID, team.ID)[0]
	if shared, err := s.SharedChannels(ctx, ada, bob, nil, first, 10); err != nil || len(shared) != 1 || shared[0].ID == first {
		t.Errorf("shared after the first: %v, %v", channelIDs(shared, chanID), err)
	}
}

func directory(t *testing.T, s Store) {
	ctx, ada, bob := t.Context(), uuid.NewV7(), uuid.NewV7()
	general := channel(t, s, chat.KindPublic, "general", ada, 1)
	random := channel(t, s, chat.KindPublic, "random", bob, 2)
	team := channel(t, s, chat.KindPrivate, "team", ada, 3)
	secret := channel(t, s, chat.KindPrivate, "secret", bob, 4)
	channel(t, s, chat.KindDirect, "ada:bob", ada, 5)
	join(t, s, general.ID, bob, chat.RoleMember, 6)
	old := channel(t, s, chat.KindPublic, "old", bob, 7)
	archived := at(8)
	old.ArchivedAt = &archived
	if err := s.UpdateChannel(ctx, old); err != nil {
		t.Fatal(err)
	}
	list := func(l channels.DirectoryListing) []string {
		t.Helper()
		l.Caller, l.Limit = ada, 10
		got, err := s.Directory(ctx, l)
		if err != nil {
			t.Fatal(err)
		}
		names := make([]string, len(got))
		for i, c := range got {
			names[i] = c.Name
		}
		return names
	}
	byName := channels.DirectoryListing{Sort: channels.SortByName, Type: channels.TypeAll, Show: channels.ShowAll, PublicReads: true}
	if got := list(byName); !slices.Equal(got, []string{"general", "random", "team"}) {
		t.Errorf("all by name, without another's private one, a direct one or an archived one: %v", got)
	}
	_ = secret
	for _, c := range []struct {
		change func(*channels.DirectoryListing)
		want   []string
	}{
		{func(l *channels.DirectoryListing) { l.Type = channels.TypePublic }, []string{"general", "random"}},
		{func(l *channels.DirectoryListing) { l.Type = channels.TypePrivate }, []string{"team"}},
		{func(l *channels.DirectoryListing) { l.Type = channels.TypeArchived }, []string{"old"}},
		{func(l *channels.DirectoryListing) { l.Show = channels.ShowJoined }, []string{"general", "team"}},
		{func(l *channels.DirectoryListing) { l.Show = channels.ShowNotJoined }, []string{"random"}},
		{func(l *channels.DirectoryListing) { l.Text = "RAN" }, []string{"random"}},
		{func(l *channels.DirectoryListing) { l.Sort = channels.SortNewest }, []string{"team", "random", "general"}},
		{func(l *channels.DirectoryListing) { l.Sort = channels.SortByMembers }, []string{"general", "random", "team"}},
		{func(l *channels.DirectoryListing) { l.PublicReads = false }, []string{"general", "team"}},
		{func(l *channels.DirectoryListing) { l.Reach = []uuid.UUID{random.ID, team.ID} }, []string{"random", "team"}},
		{func(l *channels.DirectoryListing) { l.After = &channels.DirectoryKey{Name: "general", ID: general.ID} }, []string{"random", "team"}},
	} {
		l := byName
		c.change(&l)
		if got := list(l); !slices.Equal(got, c.want) {
			t.Errorf("%+v: %v, want %v", l, got, c.want)
		}
	}
	listing := channels.DirectoryListing{
		Sort: channels.SortByName, Type: channels.TypePublic, Show: channels.ShowAll, PublicReads: true, Caller: ada, Limit: 1,
	}
	got, err := s.Directory(ctx, listing)
	if err != nil || len(got) != 1 || got[0].Members != 2 || got[0].Role != chat.RoleOwner {
		t.Errorf("the first public one, with its members and ada's role: %+v, %v", got, err)
	}
}

func posters(t *testing.T, s Store) {
	ctx, ada := t.Context(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "news", ada, 1)
	other := channel(t, s, chat.KindPublic, "other", ada, 2)
	writer := chat.Poster{Kind: chat.PosterAccount, ID: uuid.NewV7()}
	editors := chat.Poster{Kind: chat.PosterGroup, ID: uuid.NewV7()}
	if err := s.SetChannelPosters(ctx, c.ID, []chat.Poster{editors, writer}, at(3)); err != nil {
		t.Fatal(err)
	}
	if err := s.SetChannelPosters(ctx, other.ID, []chat.Poster{writer}, at(3)); err != nil {
		t.Fatal(err)
	}
	if got, want := must(s.ChannelPosters(ctx, c.ID))(t), []chat.Poster{editors, writer}; !slices.Equal(got, want) {
		t.Errorf("named at once, in the order named: %v, want %v", got, want)
	}
	later := chat.Poster{Kind: chat.PosterAccount, ID: uuid.NewV7()}
	if err := s.SetChannelPosters(ctx, c.ID, []chat.Poster{later, editors, writer}, at(3).Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if got, want := must(s.ChannelPosters(ctx, c.ID))(t), []chat.Poster{editors, writer, later}; !slices.Equal(got, want) {
		t.Errorf("the ones named before keep their time: %v, want %v", got, want)
	}
	if err := s.SetChannelPosters(ctx, c.ID, []chat.Poster{writer}, at(4)); err != nil {
		t.Fatal(err)
	}
	if got, err := s.ChannelPosters(ctx, c.ID); err != nil || !slices.Equal(got, []chat.Poster{writer}) {
		t.Errorf("posters replaced: %v, %v", got, err)
	}
	if named, err := s.ForgetPoster(ctx, writer); err != nil || !sameSet(named, []uuid.UUID{c.ID, other.ID}) {
		t.Errorf("forgotten in: %v, %v", named, err)
	}
	if got, err := s.ChannelPosters(ctx, c.ID); err != nil || len(got) != 0 {
		t.Errorf("posters after forgetting: %v, %v", got, err)
	}
}

func memberIDs(ms []chat.Member) []uuid.UUID {
	out := make([]uuid.UUID, len(ms))
	for i, m := range ms {
		out[i] = m.UserID
	}
	return out
}

// sameSet says a and b hold the same ids, in any order.
func sameSet(a, b []uuid.UUID) bool {
	return slices.Equal(sorted(a...), sorted(b...))
}

// sorted returns the ids in id order.
func sorted(ids ...uuid.UUID) []uuid.UUID {
	out := slices.Clone(ids)
	slices.SortFunc(out, func(a, b uuid.UUID) int { return a.Compare(b) })
	return out
}
