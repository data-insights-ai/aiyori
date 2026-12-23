// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package grouplinks

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Follow makes the channels linked to the group follow one of its
// people: a member joins those they are not in, through the group; one
// who left it leaves those they came to only through it. Link leaves most
// of a large group's joins to it. It checks no caller: the groups module calls it
// once the change committed, locking the group shared so no later change
// of the same person overtakes it, and calls it again should it fail.
// Running it twice changes nothing. It holds one channel after another
// until the caller's transaction ends, so it takes them all in the order
// of their ids, whether it joins or leaves.
// since is when the person joined the group: one taken out of a channel
// by hand after that stays out (docs/explanation/user-groups.md).
func (s *Service) Follow(ctx context.Context, groupID, userID uuid.UUID, member bool, since time.Time) error {
	all, err := s.store.ChannelsThroughGroup(ctx, groupID, userID)
	if err != nil {
		return err
	}
	linked := map[uuid.UUID]bool{}
	if member {
		links, err := s.store.GroupLinksOfGroup(ctx, groupID)
		if err != nil {
			return err
		}
		for _, l := range links {
			linked[l.ChannelID] = true
			all = append(all, l.ChannelID)
		}
	}
	slices.SortFunc(all, uuid.UUID.Compare)
	for _, channelID := range slices.Compact(all) {
		if linked[channelID] {
			err = s.join(ctx, channelID, groupID, userID, since)
		} else {
			_, err = s.leave(ctx, Followed{channelID, groupID}, []uuid.UUID{userID}, member)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// Forget removes a deleted group's links, those who came only through it
// leave, and its place on poster lists (forgetPoster). The groups module
// calls it when the group is gone.
func (s *Service) Forget(ctx context.Context, groupID uuid.UUID) error {
	if err := s.forgetPoster(ctx, groupID); err != nil {
		return err
	}
	links, err := s.store.GroupLinksOfGroup(ctx, groupID)
	if err != nil {
		return err
	}
	for _, l := range links {
		if err := s.unlink(ctx, l); err != nil {
			return err
		}
		s.k.Record(ctx, identity.Principal{}, audit.ChannelGroupUnlinked, chat.ChannelTarget(l.ChannelID),
			map[string]string{"group": groupID.String(), "reason": "deleted"})
	}
	return nil
}

// join adds the person to the channel through the group, unless they are
// a guest (never through a group, docs/explanation/guests.md) or the channel is archived.
// A member through another group notes this one too; one who came by
// hand stays as they came. One taken out by hand at or after since stays
// out; a zero since (a new link) brings them in.
func (s *Service) join(ctx context.Context, channelID, groupID, userID uuid.UUID, since time.Time) error {
	guests, err := s.k.Accounts().Guests(ctx, []uuid.UUID{userID})
	if err != nil {
		return fmt.Errorf("check guests: %w", err)
	}
	if len(guests) > 0 {
		return nil
	}
	joined := false
	err = chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		if open, err := lockForLink(ctx, tx, channelID, groupID); err != nil || !open {
			return err
		}
		if _, err := tx.Member(ctx, channelID, userID); err == nil {
			return s.alsoThrough(ctx, tx, events, channelID, groupID, userID)
		} else if !errors.Is(err, chat.ErrNotFound) {
			return err
		}
		if out, err := removedSince(ctx, tx, channelID, userID, since); err != nil || out {
			return err
		}
		m := chat.Member{ChannelID: channelID, UserID: userID, Role: chat.RoleMember, JoinedAt: s.k.Now()}
		if joined, err = tx.InsertNewMember(ctx, m); err != nil || !joined {
			return err
		}
		author, system := chat.Membership(ctx, userID, true)
		if err := chat.PostSystem(ctx, tx, channelID, author, m.JoinedAt, system); err != nil {
			return err
		}
		ev := chat.ChannelEvent(chat.MemberAdded, channelID)
		ev.UserID = userID
		events.Add(ev)
		events.ToMembers([]chat.Member{m})
		if err := tx.AddMemberGroup(ctx, channelID, userID, groupID); err != nil {
			return err
		}
		return tx.Notify(ctx, notice(channelID, groupID, userID, SourceJoined))
	})
	if err == nil && joined {
		s.k.Record(ctx, identity.Principal{}, audit.MemberAdded, chat.MemberTarget(channelID, userID),
			map[string]string{"role": string(chat.RoleMember), "group": groupID.String(), "reason": "group"})
	}
	return err
}

// lockForLink locks the channel and reports whether the person may join
// through the link: the channel is not archived nor end-to-end encrypted
// (whose members its owners choose) and the link is still
// there (unlink takes this lock to remove it).
func lockForLink(ctx context.Context, tx Store, channelID, groupID uuid.UUID) (bool, error) {
	c, err := tx.ChannelForUpdate(ctx, channelID)
	if err != nil || c.Archived() || c.Encrypted {
		return false, err
	}
	if _, err := tx.GroupLink(ctx, channelID, groupID); errors.Is(err, chat.ErrNotFound) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	return true, nil
}

// removedSince reports whether the person was taken out of the channel by
// hand at or after since.
func removedSince(ctx context.Context, tx Store, channelID, userID uuid.UUID, since time.Time) (bool, error) {
	if since.IsZero() {
		return false, nil
	}
	at, ok, err := tx.RemovedByHand(ctx, channelID, userID)
	return ok && !at.Before(since), err
}

// alsoThrough notes the group for a member who came through another one;
// one who came by hand has none and stays a member by hand.
func (s *Service) alsoThrough(ctx context.Context, tx Store, events *chat.Events, channelID, groupID, userID uuid.UUID) error {
	through, err := tx.MemberGroups(ctx, channelID, userID)
	if err != nil || len(through) == 0 || slices.Contains(through, groupID) {
		return err
	}
	events.Add(chat.ChannelEvent(chat.GroupLinksChanged, channelID))
	return tx.AddMemberGroup(ctx, channelID, userID, groupID)
}

// leave takes people out of a channel whom only the group kept there
// (takeOut). Those still in the group (member) leave only when the channel
// follows it no more.
func (s *Service) leave(ctx context.Context, f Followed, people []uuid.UUID, member bool) (int, error) {
	if done, err := followed(ctx, s.store, f, member); err != nil || done {
		return 0, err
	}
	var out left
	err := chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		out = left{}
		// The channel first, as join takes it: a join through another
		// group commits its row before this reads what is left.
		if _, err := tx.ChannelForUpdate(ctx, f.ChannelID); err != nil {
			return err
		}
		// Linked again meanwhile.
		if done, err := followed(ctx, tx, f, member); err != nil || done {
			return err
		}
		var err error
		if out, err = s.takeOut(ctx, tx, events, f, people); err == nil && out.stayed {
			events.Add(chat.ChannelEvent(chat.GroupLinksChanged, f.ChannelID))
		}
		return err
	})
	if err != nil {
		return 0, err
	}
	s.recordLeft(ctx, out)
	return len(out.people), nil
}

// left are who left a channel with a group: people, the service accounts
// of their own that left with them, by owner, and whether others stayed
// who came through that group too.
type left struct {
	Followed
	people   []uuid.UUID
	withThem map[uuid.UUID][]uuid.UUID
	stayed   bool
}

// takeOut forgets in tx, which holds the channel, that people (nil for
// everyone) came through the group. Those it was the last group of leave
// the channel and are told; an owner stays: a promotion is a hand's
// choice. All of them go in a few statements, as posting waits meanwhile.
func (s *Service) takeOut(ctx context.Context, tx Store, events *chat.Events, f Followed, people []uuid.UUID) (left, error) {
	leaving, stay, err := tx.LeaveGroup(ctx, f.ChannelID, f.GroupID, people)
	if err != nil {
		return left{}, err
	}
	out := left{Followed: f, people: leaving, stayed: len(stay) > 0}
	if len(leaving) == 0 {
		return out, nil
	}
	owned, err := s.k.Accounts().ServiceAccountsOf(ctx, leaving)
	if err != nil {
		return left{}, fmt.Errorf("look up service accounts: %w", err)
	}
	if out.withThem, err = channels.RemoveWithOwned(ctx, tx, events, f.ChannelID, leaving, owned, s.k.Now()); err != nil {
		return left{}, err
	}
	notices := make([]notify.Message, len(leaving))
	for i, userID := range leaving {
		notices[i] = notice(f.ChannelID, f.GroupID, userID, SourceLeft)
	}
	return out, tx.Notify(ctx, notices...)
}

// recordLeft audits who left.
func (s *Service) recordLeft(ctx context.Context, out left) {
	for _, userID := range out.people {
		s.k.Record(ctx, identity.Principal{}, audit.MemberRemoved, chat.MemberTarget(out.ChannelID, userID),
			map[string]string{"group": out.GroupID.String(), "reason": "group"})
		channels.RecordOwnedLeft(ctx, s.k, identity.Principal{}, out.ChannelID, userID, out.withThem[userID])
	}
}

// Sweep takes out of every channel those who came through a group that is
// linked there no more, and returns how many left. An unlink takes them
// out itself; this finishes one of an earlier release whose work after
// the answer was lost. The groups module calls it from time to time.
func (s *Service) Sweep(ctx context.Context) (int, error) {
	unfollowed, err := s.store.Unfollowed(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	var errs []error
	for _, f := range unfollowed {
		// One that fails keeps nobody in another channel.
		gone, err := s.leave(ctx, f, nil, true)
		errs = append(errs, err)
		n += gone
	}
	return n, errors.Join(errs...)
}

// followed reports whether the channel follows the group and its members
// (member) are meant: they stay then.
func followed(ctx context.Context, s Store, f Followed, member bool) (bool, error) {
	if !member {
		return false, nil
	}
	if _, err := s.GroupLink(ctx, f.ChannelID, f.GroupID); errors.Is(err, chat.ErrNotFound) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	return true, nil
}

// The notifications of a linked group's change of a membership (docs/explanation/user-groups.md),
// about the group (SubjectGroup): it added the person to the channel or
// took them out, or a link the person made under their right as the
// group's manager went with that right.
const (
	SourceJoined   notify.Source = "groupJoined"
	SourceLeft     notify.Source = "groupLeft"
	SourceUnlinked notify.Source = "groupUnlinked"
)

// SubjectGroup is the kind of a notification's subject that is a group.
const SubjectGroup = "group"

// lines are what the pushes of the notifications say.
var lines = map[notify.Source]notify.Line{
	SourceJoined: {
		"en": "A group added you to {place}",
		"de": "Eine Gruppe hat Sie zu {place} hinzugefügt",
		"es": "Un grupo le añadió a {place}",
	},
	SourceLeft: {
		"en": "A group took you out of {place}",
		"de": "Eine Gruppe hat Sie aus {place} entfernt",
		"es": "Un grupo le quitó de {place}",
	},
	SourceUnlinked: {
		"en": "Your group link in {place} went with your right to manage the group",
		"de": "Ihre Gruppenverknüpfung in {place} endete mit Ihrem Recht, die Gruppe zu verwalten",
		"es": "Su vínculo de grupo en {place} terminó con su derecho a gestionar el grupo",
	},
}

// notice tells the person of the change, in the transaction that makes
// it: a retried Follow changes nothing and tells nothing again.
func notice(channelID, groupID, userID uuid.UUID, source notify.Source) notify.Request {
	r := notify.NewRequest()
	r.ChannelID, r.Subject, r.Line = channelID, notify.Subject{Kind: SubjectGroup, ID: groupID}, lines[source]
	// Taken out, or their link went: it reaches them though they may no
	// longer read the channel.
	r.Removed = source != SourceJoined
	r.Recipients = []notify.Recipient{{UserID: userID, Source: source}}
	return r
}

// forgetPoster drops a deleted group from every poster list and tells
// those channels' readers (channel.updated), whose people may post no
// more through it; each change is audited.
func (s *Service) forgetPoster(ctx context.Context, groupID uuid.UUID) error {
	var channels []uuid.UUID
	err := chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		var err error
		if channels, err = tx.ForgetPoster(ctx, chat.Poster{Kind: chat.PosterGroup, ID: groupID}); err != nil {
			return err
		}
		for _, id := range channels {
			events.Add(chat.ChannelEvent(chat.ChannelUpdated, id))
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, id := range channels {
		s.k.Record(ctx, identity.Principal{}, audit.ChannelPostersChanged, chat.ChannelTarget(id),
			map[string]string{"removed": string(chat.PosterGroup) + ":" + groupID.String(), "reason": "deleted"})
	}
	return nil
}
