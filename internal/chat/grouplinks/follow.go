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
// who left it leaves those they came to only through it, and a member
// those whose link went (unlinkIf leaves most of a large group to it, as
// Link does the joins). It checks no caller: the groups module calls it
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
			err = s.leave(ctx, channelID, groupID, userID, member)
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

// leave forgets that the person came through the group; when it was the
// last group they came through, they leave the channel. An owner stays:
// a promotion is a hand's choice. One in the group still (member) leaves
// only when the channel follows it no more.
func (s *Service) leave(ctx context.Context, channelID, groupID, userID uuid.UUID, member bool) error {
	if done, err := followed(ctx, s.store, channelID, groupID, member); err != nil || done {
		return err
	}
	owned, err := s.k.Accounts().ServiceAccountsOwnedBy(ctx, userID)
	if err != nil {
		return fmt.Errorf("look up service accounts: %w", err)
	}
	left := false
	var withThem []uuid.UUID
	err = chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		// The channel first, as join takes it: a join through another
		// group commits its row before this reads what is left.
		if _, err := tx.ChannelForUpdate(ctx, channelID); err != nil {
			return err
		}
		// Linked again meanwhile.
		if done, err := followed(ctx, tx, channelID, groupID, member); err != nil || done {
			return err
		}
		if goes, err := dropGroup(ctx, tx, events, channelID, groupID, userID); err != nil || !goes {
			return err
		}
		if withThem, err = channels.RemoveWithOwned(ctx, tx, events, channelID, userID, owned, s.k.Now()); err != nil {
			return err
		}
		left = true
		return tx.Notify(ctx, notice(channelID, groupID, userID, SourceLeft))
	})
	if err == nil && left {
		s.k.Record(ctx, identity.Principal{}, audit.MemberRemoved, chat.MemberTarget(channelID, userID),
			map[string]string{"group": groupID.String(), "reason": "group"})
		channels.RecordOwnedLeft(ctx, s.k, identity.Principal{}, channelID, userID, withThem)
	}
	return err
}

// dropGroup forgets that the person came through the group, and reports
// whether nothing else keeps them in the channel.
func dropGroup(ctx context.Context, tx Store, events *chat.Events, channelID, groupID, userID uuid.UUID) (bool, error) {
	dropped, err := tx.DropMemberGroup(ctx, channelID, userID, groupID)
	if err != nil || !dropped {
		return false, err
	}
	rest, err := tx.MemberGroups(ctx, channelID, userID)
	if err != nil {
		return false, err
	}
	m, err := tx.Member(ctx, channelID, userID)
	if err != nil {
		return false, err
	}
	if len(rest) > 0 || m.Role == chat.RoleOwner {
		// Still a member, through one group fewer.
		events.Add(chat.ChannelEvent(chat.GroupLinksChanged, channelID))
		return false, nil
	}
	return true, nil
}

// followed reports whether the channel follows the group and the person is
// one of its members (member): they stay then.
func followed(ctx context.Context, s Store, channelID, groupID uuid.UUID, member bool) (bool, error) {
	if !member {
		return false, nil
	}
	if _, err := s.GroupLink(ctx, channelID, groupID); errors.Is(err, chat.ErrNotFound) {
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
