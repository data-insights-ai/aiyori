// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chattest

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/grouplinks"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
)

// The groups: a fake of chat.Groups, the store of linked groups and of
// the poster lists that name groups and accounts.

// Groups is a fake of chat.Groups: each group's enabled people.
type Groups map[uuid.UUID][]uuid.UUID

// GroupMembers implements chat.Groups.
func (g Groups) GroupMembers(_ context.Context, ids []uuid.UUID) (map[uuid.UUID][]uuid.UUID, error) {
	out := map[uuid.UUID][]uuid.UUID{}
	for _, id := range ids {
		if members, ok := g[id]; ok {
			out[id] = members
		}
	}
	return out, nil
}

// GroupNames implements chat.Groups, with a name made of the id, so a test
// can tell the groups apart.
func (g Groups) GroupNames(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	out := map[uuid.UUID]string{}
	for _, id := range ids {
		if _, ok := g[id]; ok {
			out[id] = "Group " + id.String()[:8]
		}
	}
	return out, nil
}

// LockGroups implements chat.Groups: fn gets the groups' members;
// nobody manages a plain fake group.
func (g Groups) LockGroups(ctx context.Context, ids []uuid.UUID, fn func(context.Context, map[uuid.UUID]chat.LockedGroup) error) error {
	return fn(ctx, g.locked(ids, nil))
}

func (g Groups) locked(ids []uuid.UUID, creators map[uuid.UUID]uuid.UUID) map[uuid.UUID]chat.LockedGroup {
	names, _ := g.GroupNames(context.Background(), ids)
	out := map[uuid.UUID]chat.LockedGroup{}
	for _, id := range ids {
		if members, ok := g[id]; ok {
			out[id] = chat.LockedGroup{Name: names[id], People: members, Manager: creators[id]}
		}
	}
	return out
}

// FollowLater implements chat.Groups; a plain fake follows nobody later.
func (g Groups) FollowLater(context.Context, uuid.UUID, []uuid.UUID) error {
	return errors.New("chattest: Groups follow nobody later; use GroupsBy")
}

// GroupsBy are Groups with their creators, who manage them, those a
// change leaves to a later follow (Later), and a hook that runs as a lock begins, before it reads the groups: the change a
// concurrent writer commits just then (a race forced to one order).
type GroupsBy struct {
	Groups
	Creators   map[uuid.UUID]uuid.UUID
	BeforeLock func()
	Later      []uuid.UUID
}

// FollowLater implements chat.Groups: it keeps people in Later.
func (g *GroupsBy) FollowLater(_ context.Context, _ uuid.UUID, people []uuid.UUID) error {
	g.Later = append(g.Later, people...)
	return nil
}

// LockGroups implements chat.Groups.
func (g *GroupsBy) LockGroups(ctx context.Context, ids []uuid.UUID, fn func(context.Context, map[uuid.UUID]chat.LockedGroup) error) error {
	if g.BeforeLock != nil {
		g.BeforeLock()
	}
	return fn(ctx, g.locked(ids, g.Creators))
}

// The channels' linked groups (grouplinks.Store). A noted group of a
// member who is gone counts no more, as the rows go with the membership
// in the postgres store.

// LinkGroup implements grouplinks.Store.
func (s *Store) LinkGroup(_ context.Context, l grouplinks.Link) (bool, error) {
	defer s.lock()()
	key := [2]uuid.UUID{l.ChannelID, l.GroupID}
	was, ok := s.data.links[key]
	if ok {
		was.Default, was.LinkedBy, was.LinkedAs = l.Default, l.LinkedBy, l.LinkedAs
		l = was
	}
	s.data.links[key] = l
	return !ok, nil
}

// UnlinkGroup implements grouplinks.Store.
func (s *Store) UnlinkGroup(_ context.Context, channelID, groupID uuid.UUID) (bool, error) {
	defer s.lock()()
	key := [2]uuid.UUID{channelID, groupID}
	_, ok := s.data.links[key]
	delete(s.data.links, key)
	return ok, nil
}

// GroupLink implements grouplinks.Store.
func (s *Store) GroupLink(_ context.Context, channelID, groupID uuid.UUID) (grouplinks.Link, error) {
	defer s.lock()()
	l, ok := s.data.links[[2]uuid.UUID{channelID, groupID}]
	if !ok {
		return grouplinks.Link{}, chat.ErrNotFound
	}
	return l, nil
}

// GroupLinksOfChannel implements grouplinks.Store.
func (s *Store) GroupLinksOfChannel(_ context.Context, channelID uuid.UUID) ([]grouplinks.Link, error) {
	return s.links(func(l grouplinks.Link) bool { return l.ChannelID == channelID }), nil
}

// GroupLinksOfGroup implements grouplinks.Store.
func (s *Store) GroupLinksOfGroup(_ context.Context, groupID uuid.UUID) ([]grouplinks.Link, error) {
	return s.links(func(l grouplinks.Link) bool { return l.GroupID == groupID }), nil
}

func (s *Store) links(keep func(grouplinks.Link) bool) []grouplinks.Link {
	defer s.lock()()
	var out []grouplinks.Link
	for _, l := range s.data.links {
		if keep(l) {
			out = append(out, l)
		}
	}
	slices.SortFunc(out, func(a, b grouplinks.Link) int {
		return cmp.Or(a.LinkedAt.Compare(b.LinkedAt), a.ChannelID.Compare(b.ChannelID), a.GroupID.Compare(b.GroupID))
	})
	return out
}

// AddMemberGroup implements grouplinks.Store.
func (s *Store) AddMemberGroup(_ context.Context, channelID, userID, groupID uuid.UUID) error {
	defer s.lock()()
	if _, ok := s.data.members[[2]uuid.UUID{channelID, userID}]; !ok {
		return fmt.Errorf("chattest: %s is no member of %s", userID, channelID)
	}
	s.data.through[[3]uuid.UUID{channelID, userID, groupID}] = true
	return nil
}

// LeaveGroup implements grouplinks.Store.
func (s *Store) LeaveGroup(_ context.Context, channelID, groupID uuid.UUID, people []uuid.UUID) (leave, stay []uuid.UUID, err error) {
	for _, userID := range s.throughs(func(k [3]uuid.UUID) bool { return k[0] == channelID && k[2] == groupID }, 1) {
		if people != nil && !slices.Contains(people, userID) {
			continue
		}
		others := s.throughs(func(k [3]uuid.UUID) bool { return k[0] == channelID && k[1] == userID && k[2] != groupID }, 2)
		unlock := s.lock()
		delete(s.data.through, [3]uuid.UUID{channelID, userID, groupID})
		owner := s.data.members[[2]uuid.UUID{channelID, userID}].Role == chat.RoleOwner
		unlock()
		if owner || len(others) > 0 {
			stay = append(stay, userID)
		} else {
			leave = append(leave, userID)
		}
	}
	return leave, stay, nil
}

// Unfollowed implements grouplinks.Store.
func (s *Store) Unfollowed(context.Context) ([]grouplinks.Followed, error) {
	defer s.lock()()
	var out []grouplinks.Followed
	for k := range s.data.through {
		f := grouplinks.Followed{ChannelID: k[0], GroupID: k[2]}
		if _, linked := s.data.links[[2]uuid.UUID{k[0], k[2]}]; !linked && s.member(k[0], k[1]) && !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	slices.SortFunc(out, func(a, b grouplinks.Followed) int {
		return cmp.Or(a.ChannelID.Compare(b.ChannelID), a.GroupID.Compare(b.GroupID))
	})
	return out, nil
}

// MemberGroups implements grouplinks.Store.
func (s *Store) MemberGroups(_ context.Context, channelID, userID uuid.UUID) ([]uuid.UUID, error) {
	return s.throughs(func(k [3]uuid.UUID) bool { return k[0] == channelID && k[1] == userID }, 2), nil
}

// MemberGroupsOfChannel implements grouplinks.Store.
func (s *Store) MemberGroupsOfChannel(_ context.Context, channelID uuid.UUID) (map[uuid.UUID][]uuid.UUID, error) {
	defer s.lock()()
	out := map[uuid.UUID][]uuid.UUID{}
	for k := range s.data.through {
		if k[0] == channelID && s.member(k[0], k[1]) {
			out[k[1]] = append(out[k[1]], k[2])
		}
	}
	for _, groups := range out {
		slices.SortFunc(groups, uuid.UUID.Compare)
	}
	return out, nil
}

// ChannelsThroughGroup implements grouplinks.Store.
func (s *Store) ChannelsThroughGroup(_ context.Context, groupID, userID uuid.UUID) ([]uuid.UUID, error) {
	return s.throughs(func(k [3]uuid.UUID) bool { return k[1] == userID && k[2] == groupID }, 0), nil
}

// ForgetHandRemovals implements grouplinks.Store.
func (s *Store) ForgetHandRemovals(_ context.Context, channelID uuid.UUID, userIDs []uuid.UUID) error {
	defer s.lock()()
	for _, id := range userIDs {
		delete(s.data.removals, [2]uuid.UUID{channelID, id})
	}
	return nil
}

// throughs are the part at of the noted groups that keep holds, of
// members who still are.
func (s *Store) throughs(keep func([3]uuid.UUID) bool, at int) []uuid.UUID {
	defer s.lock()()
	var out []uuid.UUID
	for k := range s.data.through {
		if keep(k) && s.member(k[0], k[1]) {
			out = append(out, k[at])
		}
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return out
}

func (s *Store) member(channelID, userID uuid.UUID) bool {
	_, ok := s.data.members[[2]uuid.UUID{channelID, userID}]
	return ok
}

// MarkRemovedByHand implements channels.Store.
func (s *Store) MarkRemovedByHand(_ context.Context, channelID, userID uuid.UUID, at time.Time) error {
	defer s.lock()()
	s.data.removals[[2]uuid.UUID{channelID, userID}] = at
	return nil
}

// MarkAddedByHand implements channels.Store.
func (s *Store) MarkAddedByHand(_ context.Context, channelID, userID uuid.UUID) (bool, error) {
	defer s.lock()()
	delete(s.data.removals, [2]uuid.UUID{channelID, userID})
	through := false
	for k := range s.data.through {
		through = through || k[0] == channelID && k[1] == userID && s.member(channelID, userID)
	}
	s.forgetThrough(channelID, userID)
	return through, nil
}

// RemovedByHand implements grouplinks.Store.
func (s *Store) RemovedByHand(_ context.Context, channelID, userID uuid.UUID) (time.Time, bool, error) {
	defer s.lock()()
	at, ok := s.data.removals[[2]uuid.UUID{channelID, userID}]
	return at, ok, nil
}

// forgetThrough drops the groups a member came through; the lock is held.
func (s *Store) forgetThrough(channelID, userID uuid.UUID) {
	for k := range s.data.through {
		if k[0] == channelID && k[1] == userID {
			delete(s.data.through, k)
		}
	}
}

// FailDeleteMember has every deletion of a member fail with what fn
// returns, nil letting it pass: a crash midway, for a retry to finish.
func (s *Store) FailDeleteMember(fn func(channelID, userID uuid.UUID) error) {
	defer s.lock()()
	s.data.failDelete = fn
}

// deleteFails is what FailDeleteMember set returns for the member; the
// lock is held.
func (s *Store) deleteFails(channelID, userID uuid.UUID) error {
	if s.data.failDelete == nil {
		return nil
	}
	return s.data.failDelete(channelID, userID)
}

// wayIn is the person's linked groups by channel and their removals by
// hand, for PersonalData; the lock is held.
func (s *Store) wayIn(userID uuid.UUID) (map[uuid.UUID][]uuid.UUID, []records.HandRemoval) {
	through := map[uuid.UUID][]uuid.UUID{}
	for k := range s.data.through {
		if k[1] == userID && s.member(k[0], userID) {
			through[k[0]] = append(through[k[0]], k[2])
		}
	}
	var removals []records.HandRemoval
	for k, at := range s.data.removals {
		if k[1] == userID {
			removals = append(removals, records.HandRemoval{ChannelID: k[0], At: at})
		}
	}
	return through, removals
}

// LinkedGroupIDs implements channels.Store.
func (s *Store) LinkedGroupIDs(_ context.Context, channelID uuid.UUID) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for _, l := range s.links(func(l grouplinks.Link) bool { return l.ChannelID == channelID }) {
		out = append(out, l.GroupID)
	}
	slices.SortFunc(out, func(a, b uuid.UUID) int { return a.Compare(b) })
	return out, nil
}

// GroupLinksByLinker implements grouplinks.Store.
func (s *Store) GroupLinksByLinker(_ context.Context, userID uuid.UUID) ([]grouplinks.Link, error) {
	return s.links(func(l grouplinks.Link) bool { return l.LinkedBy == userID }), nil
}

// HoldLinksAsManager implements channels.Store.
func (s *Store) HoldLinksAsManager(_ context.Context, channelID, userID uuid.UUID) error {
	defer s.lock()()
	for k, l := range s.data.links {
		if l.ChannelID == channelID && l.LinkedAs == grouplinks.RightOwner {
			l.LinkedAs, l.LinkedBy = grouplinks.RightManager, userID
			s.data.links[k] = l
		}
	}
	return nil
}

// poster is a channel's poster with when it was named.
type poster struct {
	chat.Poster
	at time.Time
}

// ChannelPosters implements chat.Store.
func (s *Store) ChannelPosters(_ context.Context, channelID uuid.UUID) ([]chat.Poster, error) {
	defer s.lock()()
	var out []chat.Poster
	for _, p := range s.data.posters[channelID] {
		out = append(out, p.Poster)
	}
	return out, nil
}

// SetChannelPosters implements channels.Store; the slice is replaced, so
// a transaction's copy of the map never shares it.
func (s *Store) SetChannelPosters(_ context.Context, channelID uuid.UUID, posters []chat.Poster, at time.Time) error {
	defer s.lock()()
	old := s.data.posters[channelID]
	var out []poster
	for _, p := range old {
		if slices.Contains(posters, p.Poster) {
			out = append(out, p)
		}
	}
	for _, p := range posters {
		if !slices.ContainsFunc(out, func(o poster) bool { return o.ID == p.ID }) {
			out = append(out, poster{Poster: p, at: at})
		}
	}
	s.data.posters[channelID] = out
	return nil
}

// ForgetPoster implements channels.Store.
func (s *Store) ForgetPoster(_ context.Context, p chat.Poster) ([]uuid.UUID, error) {
	defer s.lock()()
	var channels []uuid.UUID
	for id, list := range s.data.posters {
		kept := slices.DeleteFunc(slices.Clone(list), func(o poster) bool { return o.Poster == p })
		if len(kept) < len(list) {
			s.data.posters[id] = kept
			channels = append(channels, id)
		}
	}
	slices.SortFunc(channels, uuid.UUID.Compare)
	return channels, nil
}

// postingOf is the channels naming userID as a poster, for the export;
// the caller holds the lock.
func (s *Store) postingOf(userID uuid.UUID) []records.PosterMark {
	var out []records.PosterMark
	for id, list := range s.data.posters {
		for _, p := range list {
			if p.Poster == (chat.Poster{Kind: chat.PosterAccount, ID: userID}) {
				out = append(out, records.PosterMark{ChannelID: id, Since: p.at})
			}
		}
	}
	slices.SortFunc(out, func(a, b records.PosterMark) int { return a.ChannelID.Compare(b.ChannelID) })
	return out
}
